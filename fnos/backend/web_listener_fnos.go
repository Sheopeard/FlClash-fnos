package core

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
)

func serveWebListener(address string, handler http.Handler) error {
	path, unix := strings.CutPrefix(address, "unix:")
	if !unix {
		return http.ListenAndServe(address, handler)
	}
	if !filepath.IsAbs(path) {
		return fmt.Errorf("Unix socket requires an absolute path: %q", path)
	}
	directory, err := os.Stat(filepath.Dir(path))
	if err != nil {
		return err
	}
	if !directory.IsDir() || directory.Mode().Perm()&0o077 != 0 {
		return fmt.Errorf("Unix socket directory must be private: %q", filepath.Dir(path))
	}

	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: path, Net: "unix"})
	if err != nil {
		return err
	}
	defer listener.Close()
	if err := os.Chmod(path, 0o600); err != nil {
		return err
	}
	return http.Serve(listener, handler)
}
