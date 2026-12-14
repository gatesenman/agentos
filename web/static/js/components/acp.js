import { openWS } from '../api.js';

// ACP uses one UTF-8 JSON-RPC object per line. Exec frames are arbitrary byte chunks.
export function connectACP(envId, launch, { onMessage, onDiagnostic, onClose }) {
  const ws = openWS(`/envs/${encodeURIComponent(envId)}/acp`);
  const pending = new Map();
  const encoder = new TextEncoder();
  const stdout = new TextDecoder();
  const stderr = new TextDecoder();
  let buffer = '', nextId = 0, failure;
  const maxLine = 16 * 1024 * 1024;
  const send = message => {
    if (ws.readyState !== WebSocket.OPEN) throw new Error('ACP connection closed');
    ws.send(encoder.encode(JSON.stringify({ ...message, jsonrpc: '2.0' }) + '\n'));
  };

  ws.onopen = () => ws.send(JSON.stringify(launch));
  ws.onmessage = ({ data }) => {
    if (typeof data === 'string') {
      const frame = JSON.parse(data);
      if (frame.type === 'error') failure = frame.message;
      if (frame.type === 'exit' && frame.code !== 0) failure = `Exit code ${frame.code}`;
      if (frame.type === 'stderr') {
        onDiagnostic(stderr.decode(Uint8Array.from(atob(frame.data), ch => ch.charCodeAt(0)), { stream: true }));
      }
      return;
    }
    buffer += stdout.decode(data, { stream: true });
    let end;
    while ((end = buffer.indexOf('\n')) !== -1) {
      if (end > maxLine) break;
      const line = buffer.slice(0, end).trim();
      buffer = buffer.slice(end + 1);
      if (!line) continue;
      let msg;
      try {
        msg = JSON.parse(line);
        if (msg?.jsonrpc !== '2.0') throw new Error('Expected JSON-RPC 2.0');
      } catch {
        onDiagnostic(line + '\n');
        continue;
      }
      const call = msg.method == null && pending.get(msg.id);
      if (call) {
        pending.delete(msg.id);
        if (msg.error) call.reject(Object.assign(new Error(msg.error.message), { code: msg.error.code }));
        else {
          try {
            // Apply state changes before processing any subsequent notification in this chunk.
            call.onResult?.(msg.result);
            call.resolve(msg.result);
          } catch (error) { call.reject(error); }
        }
      }
      onMessage(msg);
    }
    if (buffer.length > maxLine) {
      failure = 'ACP message exceeds 16 MiB';
      ws.close();
    }
  };
  ws.onclose = () => {
    const diagnostic = stderr.decode();
    if (diagnostic) onDiagnostic(diagnostic);
    const message = failure || 'ACP connection closed';
    for (const call of pending.values()) call.reject(new Error(message));
    pending.clear();
    onClose(failure);
  };
  return {
    opened: new Promise((resolve, reject) => {
      ws.addEventListener('open', resolve, { once: true });
      ws.addEventListener('close', () => reject(new Error(failure || 'ACP connection closed')), { once: true });
    }),
    close: () => ws.close(),
    isPending: id => pending.has(id),
    send,
    request(method, params, onResult) {
      const id = `agentos-${++nextId}`;
      return new Promise((resolve, reject) => {
        try {
          send({ id, method, params });
          pending.set(id, { resolve, reject, onResult });
        } catch (err) { reject(err); }
      });
    },
  };
}
