package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"strconv"
	"sync"
	"syscall"
	"time"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	socketPath := flag.String("socket", "", "fnOS gateway Unix socket path")
	upstreamSocket := flag.String("upstream-socket", "", "private FlClash-web HTTP Unix socket path")
	upstreamTCP := flag.String("upstream", "", "optional HTTP loopback upstream for local testing")
	gatewayUID := flag.String("gateway-uid", "", "additional trusted fnOS gateway process UID")
	flag.Parse()
	if *socketPath == "" || (*upstreamSocket == "") == (*upstreamTCP == "") || *socketPath == *upstreamSocket {
		return errors.New("set -socket and exactly one distinct -upstream-socket or -upstream")
	}

	transport := http.DefaultTransport.(*http.Transport).Clone()
	transport.Proxy = nil
	transport.DisableCompression = true
	defer transport.CloseIdleConnections()
	upstream := &url.URL{Scheme: "http", Host: "localhost"}
	if *upstreamSocket != "" {
		dialer := &net.Dialer{Timeout: 5 * time.Second}
		transport.DialContext = func(ctx context.Context, _, _ string) (net.Conn, error) {
			return dialer.DialContext(ctx, "unix", *upstreamSocket)
		}
	} else {
		var ok bool
		upstream, ok = loopbackURL(*upstreamTCP)
		if !ok {
			return errors.New("-upstream must be a loopback HTTP URL with an explicit port")
		}
	}

	allowedUIDs := map[uint32]bool{0: true, uint32(os.Geteuid()): true}
	if *gatewayUID != "" {
		uid, err := strconv.ParseUint(*gatewayUID, 10, 32)
		if err != nil {
			return errors.New("-gateway-uid must be a numeric Linux UID")
		}
		allowedUIDs[uint32(uid)] = true
	}
	listener, err := listenGateway(*socketPath, allowedUIDs)
	if err != nil {
		return err
	}
	defer listener.Close()

	server := &http.Server{
		Handler:           newGatewayHandler(upstream, transport),
		ReadHeaderTimeout: 8 * time.Second,
		IdleTimeout:       60 * time.Second,
		MaxHeaderBytes:    64 << 10,
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	done := make(chan struct{})
	go func() {
		defer close(done)
		<-ctx.Done()
		shutdown, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		_ = server.Shutdown(shutdown)
	}()
	err = server.Serve(listener)
	stop()
	<-done
	if errors.Is(err, http.ErrServerClosed) {
		return nil
	}
	return err
}

type gatewayListener struct {
	net.Listener
	allowedUIDs map[uint32]bool
	rejected    sync.Once
}

func listenGateway(socketPath string, allowedUIDs map[uint32]bool) (*gatewayListener, error) {
	if err := removeInactiveSocket(socketPath); err != nil {
		return nil, err
	}
	listener, err := net.Listen("unix", socketPath)
	if err != nil {
		return nil, err
	}
	// The fnOS worker must be able to reach the socket. SO_PEERCRED authorizes the peer before HTTP is read.
	if err = os.Chmod(socketPath, 0666); err != nil {
		_ = listener.Close()
		return nil, err
	}
	return &gatewayListener{Listener: listener, allowedUIDs: allowedUIDs}, nil
}

func removeInactiveSocket(socketPath string) error {
	info, err := os.Lstat(socketPath)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	if info.Mode()&os.ModeSocket == 0 {
		return fmt.Errorf("gateway path is not a socket: %s", socketPath)
	}
	conn, err := net.DialTimeout("unix", socketPath, 500*time.Millisecond)
	if err == nil {
		_ = conn.Close()
		return fmt.Errorf("gateway socket is already in use: %s", socketPath)
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return err
	}
	return os.Remove(socketPath)
}

func (l *gatewayListener) Accept() (net.Conn, error) {
	for {
		conn, err := l.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uid, ok := peerUID(conn.(*net.UnixConn))
		if ok && l.allowedUIDs[uid] {
			return conn, nil
		}
		if ok {
			l.rejected.Do(func() { log.Printf("Rejected untrusted fnOS gateway peer UID %d", uid) })
		}
		_ = conn.Close()
	}
}

func peerUID(conn *net.UnixConn) (uint32, bool) {
	raw, err := conn.SyscallConn()
	if err != nil {
		return 0, false
	}
	var cred *syscall.Ucred
	if err := raw.Control(func(fd uintptr) {
		cred, _ = syscall.GetsockoptUcred(int(fd), syscall.SOL_SOCKET, syscall.SO_PEERCRED)
	}); err != nil || cred == nil {
		return 0, false
	}
	return cred.Uid, true
}
