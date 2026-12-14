import { apiFetch, openWS } from '../api.js';

const maxTextBytes = 2 * 1024 * 1024;
const maxTerminalBytes = 1024 * 1024;
const fileMethods = ['fs/read_text_file', 'fs/write_text_file'];
const terminalMethods = ['terminal/create', 'terminal/output', 'terminal/wait_for_exit', 'terminal/kill', 'terminal/release'];
const encoder = new TextEncoder();
const invalid = message => Object.assign(new Error(message), { code: -32602 });

export function envMap(variables, version = 2) {
  if (variables == null) return {};
  const entries = version === 1 && !Array.isArray(variables) && typeof variables === 'object'
    ? Object.entries(variables) : Array.isArray(variables) ? variables.map(item => [item?.name, item?.value]) : null;
  if (!entries || entries.some(([name, value]) => typeof name !== 'string' || !name ||
      /[=\0]/.test(name) || typeof value !== 'string' || value.includes('\0'))) {
    throw invalid('Invalid ACP environment variables');
  }
  return Object.fromEntries(entries);
}

export function acpCommand(command, args = []) {
  if (typeof command !== 'string' || !command.trim() || command.includes('\0') || !Array.isArray(args) ||
      args.some(arg => typeof arg !== 'string' || arg.includes('\0'))) throw invalid('Invalid ACP command or arguments');
  return [command, ...args];
}

export function openACPTerminal(envId, launch) {
  const ws = openWS(`/envs/${encodeURIComponent(envId)}/acp/terminal`);
  ws.addEventListener('open', () => ws.send(JSON.stringify(launch)), { once: true });
  return ws;
}

function absolute(path) {
  return typeof path === 'string' && !path.includes('\0') && /^(?:\/|[A-Za-z]:[/\\]|\\\\[^\\]+\\[^\\]+)/.test(path);
}

// Lexical containment is used for the approval prompt. The environment may
// resolve symlinks and junctions, so the user approves each operation.
function withinWorkspace(path, cwd) {
  const windows = /^[A-Za-z]:|^\\\\/.test(cwd);
  const normalize = value => {
    const parts = (windows ? value.toLowerCase().replaceAll('\\', '/') : value).split('/');
    const root = parts.shift();
    const names = [];
    for (const item of parts) {
      if (item === '..') names.pop();
      else if (item && item !== '.') names.push(item);
    }
    return [root, ...names];
  };
  const root = normalize(cwd), target = normalize(path);
  return root.every((part, index) => part === target[index]);
}

async function readText(response) {
  const reader = response.body.getReader();
  const decoder = new TextDecoder('utf-8', { fatal: true });
  let size = 0, content = '';
  try {
    for (;;) {
      const { done, value } = await reader.read();
      if (done) return content + decoder.decode();
      size += value.byteLength;
      if (size > maxTextBytes) throw new Error('ACP text file exceeds 2 MiB');
      content += decoder.decode(value, { stream: true });
    }
  } finally { await reader.cancel().catch(() => {}); }
}

function makeTerminal(envId, launch, limit, render) {
  const ws = openACPTerminal(envId, launch);
  let output = new Uint8Array(0), truncated = false, exitStatus, failure;
  let resolveReady, rejectReady, resolveDone;
  const ready = new Promise((resolve, reject) => { resolveReady = resolve; rejectReady = reject; });
  const done = new Promise(resolve => { resolveDone = resolve; });
  const snapshot = () => ({
    output: new TextDecoder().decode(output, { stream: !exitStatus }), truncated, ...(exitStatus && { exitStatus }),
  });
  ws.onmessage = ({ data }) => {
    if (typeof data === 'string') {
      const frame = JSON.parse(data);
      if (frame.type === 'ready') resolveReady();
      if (frame.type === 'error') failure = new Error(frame.message);
      if (frame.type === 'exit') exitStatus = { exitCode: frame.code >= 0 ? frame.code : null, signal: null };
      return;
    }
    const chunk = new Uint8Array(data);
    const retained = Math.min(chunk.length, limit);
    const previous = Math.min(output.length, limit - retained);
    truncated ||= chunk.length > retained || previous < output.length;
    const next = new Uint8Array(previous + retained);
    next.set(output.subarray(output.length - previous));
    next.set(chunk.subarray(chunk.length - retained), previous);
    output = next;
    if (retained && truncated) {
      let start = 0;
      while (start < output.length && (output[start] & 0xc0) === 0x80) start++;
      output = output.subarray(start);
    }
    render?.(snapshot().output);
  };
  ws.onclose = () => {
    rejectReady(failure || new Error('ACP terminal closed before it started'));
    exitStatus ??= { exitCode: null, signal: null };
    resolveDone(exitStatus);
  };
  return {
    ready, done, snapshot, stop: () => ws.close(),
    kill: async () => {
      if (ws.readyState === WebSocket.OPEN) {
        ws.send(JSON.stringify({ type: 'stop' }));
        // A node below the terminal protocol version may not understand stop.
        const fallback = setTimeout(() => ws.close(), 5000);
        try { await done; } finally { clearTimeout(fallback); }
      } else await done;
    },
  };
}

export function acpEnvironment(envId, cwd, { files, commands }) {
  const active = new Map();
  let closed = false;
  let serial = 0;
  const cap = { ...(files && { fs: { readTextFile: true, writeTextFile: true } }),
    ...(commands && { terminal: true }) };

  async function file(method, params, signal) {
    const url = `/envs/${encodeURIComponent(envId)}/files/content?` + new URLSearchParams({ path: params.path });
    const write = method === 'fs/write_text_file';
    const res = await apiFetch(url, { signal, ...(write && { method: 'PUT', body: params.content }) });
    if (!res.ok) throw new Error('Environment file operation failed (HTTP ' + res.status + ')');
    if (write) return {};
    const content = await readText(res);
    if (params.line == null && params.limit == null) return { content };
    const lines = content.match(/[^\n]*\n|[^\n]+$/g) || [];
    const first = (params.line ?? 1) - 1;
    return { content: lines.slice(first, params.limit == null ? undefined : first + params.limit).join('') };
  }

  return {
    cap,
    supports: method => (files && fileMethods.includes(method)) || (commands && terminalMethods.includes(method)),
    prepare(method, params) {
      if (closed) throw new Error('ACP environment closed');
      if (fileMethods.includes(method)) {
        if (!absolute(params.path)) throw invalid('ACP requires an absolute environment file path');
        const write = method === 'fs/write_text_file';
        if (write && (typeof params.content !== 'string' || encoder.encode(params.content).length > maxTextBytes)) {
          throw invalid('ACP write requires text up to 2 MiB');
        }
        if (!write && ((params.line != null && (!Number.isSafeInteger(params.line) || params.line < 1)) ||
            (params.limit != null && (!Number.isSafeInteger(params.limit) || params.limit < 0)))) {
          throw invalid('Invalid ACP file line or limit');
        }
        return { confirm: write ? { path: params.path, content: params.content } : { path: params.path },
          outsideWorkspace: !withinWorkspace(params.path, cwd),
          run: signal => file(method, params, signal) };
      }
      if (method === 'terminal/create') {
        const launch = { cmd: acpCommand(params.command, params.args), env: envMap(params.env), work_dir: params.cwd || cwd };
        if (!absolute(launch.work_dir)) throw invalid('ACP requires an absolute terminal working directory');
        const requestedLimit = params.outputByteLimit ?? maxTerminalBytes;
        if (!Number.isSafeInteger(requestedLimit) || requestedLimit < 0) throw invalid('Invalid ACP terminal output limit');
        const limit = Math.min(requestedLimit, maxTerminalBytes);
        return { confirm: launch, outsideWorkspace: !withinWorkspace(launch.work_dir, cwd), run: async (signal, render) => {
          signal.throwIfAborted();
          if (closed) throw new Error('ACP environment closed');
          if (active.size >= 8) throw new Error('ACP terminal limit reached');
          const terminalId = 'agentos-terminal-' + ++serial;
          const terminal = makeTerminal(envId, launch, limit, render);
          active.set(terminalId, { terminal, sessionId: params.sessionId });
          signal.addEventListener('abort', terminal.stop, { once: true });
          try {
            await terminal.ready;
            signal.throwIfAborted();
            return { terminalId };
          } catch (error) {
            active.delete(terminalId);
            terminal.stop();
            throw error;
          } finally { signal.removeEventListener('abort', terminal.stop); }
        } };
      }
      const entry = active.get(params.terminalId);
      if (!entry || entry.sessionId !== params.sessionId) throw invalid('Unknown ACP terminal in this session');
      const { terminal } = entry;
      return { run: async () => {
        if (method === 'terminal/output') return terminal.snapshot();
        if (method === 'terminal/wait_for_exit') return terminal.done;
        await terminal.kill();
        if (method === 'terminal/release') active.delete(params.terminalId);
        return {};
      } };
    },
    closeSession(sessionId) {
      for (const [id, entry] of active) {
        if (entry.sessionId !== sessionId) continue;
        entry.terminal.stop();
        active.delete(id);
      }
    },
    close() {
      closed = true;
      for (const entry of active.values()) entry.terminal.stop();
      active.clear();
    },
  };
}
