const CONNECT_TIMEOUT_MS = 6_000;
const CALL_TIMEOUT_MS = 8_000;

export function connectCore({ onDisconnect } = {}) {
  const url = new URL('../ws/core', location.href);
  url.protocol = url.protocol === 'https:' ? 'wss:' : 'ws:';

  return new Promise((resolve, reject) => {
    const socket = new WebSocket(url);
    const pending = new Map();
    let nextID = 0;
    let opened = false;
    let closed = false;

    const connectTimer = setTimeout(() => {
      disconnect(new Error('连接 FlClash 内核超时'));
    }, CONNECT_TIMEOUT_MS);

    function disconnect(error, notify = true) {
      if (closed) return;
      closed = true;
      clearTimeout(connectTimer);
      for (const request of pending.values()) {
        clearTimeout(request.timer);
        request.reject(error);
      }
      pending.clear();
      if (socket.readyState < WebSocket.CLOSING) socket.close();
      if (!opened) reject(error);
      else if (notify) onDisconnect?.(error);
    }

    function call(method, args = null) {
      if (closed || socket.readyState !== WebSocket.OPEN) {
        return Promise.reject(new Error('FlClash 内核连接已断开'));
      }
      const id = String(++nextID);
      return new Promise((resolveCall, rejectCall) => {
        const timer = setTimeout(() => {
          pending.delete(id);
          rejectCall(new Error(`FlClash 内核请求超时（${method}）`));
        }, CALL_TIMEOUT_MS);
        pending.set(id, { resolve: resolveCall, reject: rejectCall, timer });
        try {
          socket.send(JSON.stringify({ id, method, arguments: args }));
        } catch (error) {
          clearTimeout(timer);
          pending.delete(id);
          rejectCall(error);
        }
      });
    }

    socket.addEventListener('open', () => {
      if (closed) return;
      opened = true;
      clearTimeout(connectTimer);
      resolve({
        call,
        close() {
          disconnect(new Error('FlClash 内核连接已关闭'), false);
        },
      });
    });

    socket.addEventListener('message', ({ data }) => {
      if (typeof data !== 'string') return;
      let response;
      try {
        response = JSON.parse(data);
      } catch {
        return;
      }
      const id = response?.id;
      const request = pending.get(id);
      if (!request) return;
      pending.delete(id);
      clearTimeout(request.timer);
      if (response.error) {
        request.reject(new Error(response.error.message || 'FlClash 内核请求失败'));
      } else {
        request.resolve(response.result);
      }
    });

    socket.addEventListener('error', () => {
      disconnect(new Error('无法连接 FlClash 内核'));
    });
    socket.addEventListener('close', () => {
      disconnect(new Error('FlClash 内核连接已断开'));
    });
  });
}
