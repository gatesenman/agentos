// Run with node --test web/tests/acp-environment.test.mjs.
import assert from 'node:assert/strict';
global.location = { search: '', protocol: 'http:', host: 'agentos.test' };
const { acpEnvironment } = await import('../static/js/components/acp-environment.js');
const requests = new Map();
let ws;
global.fetch = async (url, options) => {
  requests.set(options.method || 'GET', { url, options });
  return options.method ? new Response(null, { status: 204 }) : new Response('一\r\n二\r\n三');
};
global.WebSocket = class extends EventTarget {
  static OPEN = 1;
  constructor(url) { super(); this.url = url; this.readyState = 1; ws = this; queueMicrotask(() => this.dispatchEvent(new Event('open'))); }
  send(text) {
    const message = JSON.parse(text);
    if (message.type === 'stop') {
      this.emit({ type: 'exit', code: -1 });
      this.close();
    } else this.launch = message;
  }
  close() { if (this.readyState === 3) return; this.readyState = 3; this.onclose(); }
  emit(data) { this.onmessage({ data: typeof data === 'string' ? new TextEncoder().encode(data).buffer : JSON.stringify(data) }); }
};
const signal = new AbortController().signal;
const target = acpEnvironment('target', '/work', { files: true, commands: true });
assert.deepEqual(target.cap, { fs: { readTextFile: true, writeTextFile: true }, terminal: true });
const read = target.prepare('fs/read_text_file', { path: '/test/你好.txt', line: 2, limit: 1 });
assert.equal(read.outsideWorkspace, true);
assert.equal(target.prepare('fs/read_text_file', { path: '/work/hello.txt' }).outsideWorkspace, false);
assert.equal(target.prepare('fs/read_text_file', { path: '/work/../hello.txt' }).outsideWorkspace, true);
assert.equal(requests.size, 0);
assert.deepEqual(await read.run(signal), { content: '二\r\n' });
assert.equal(new URL(requests.get('GET').url, 'http://agentos.test').searchParams.get('path'), '/test/你好.txt');
await target.prepare('fs/write_text_file', { path: 'C:\\work\\file.txt', content: '新的文件' }).run(signal);
assert.equal(requests.get('PUT').options.body, '新的文件');
assert.throws(() => target.prepare('fs/write_text_file', { path: 'file.txt', content: 'x' }), /absolute/);
assert.throws(() => target.prepare('fs/read_text_file', { path: '/test', line: 0 }), /line/);
const sessionId = 'session';
const create = target.prepare('terminal/create', { sessionId, command: 'test', args: ['two words'], env: [{ name: 'X', value: 'Y' }], outputByteLimit: 6 });
const result = create.run(signal);
await new Promise(resolve => setImmediate(resolve));
assert.match(ws.url, /\/target\/acp\/terminal$/);
assert.deepEqual(ws.launch, { cmd: ['test', 'two words'], work_dir: '/work', env: { X: 'Y' } });
ws.emit({ type: 'ready' });
const { terminalId } = await result;
assert.throws(() => target.prepare('terminal/output', { sessionId: 'different', terminalId }), /Unknown ACP terminal/);
ws.emit('一二');
ws.emit('三四五');
const output = await target.prepare('terminal/output', { sessionId, terminalId }).run(signal);
assert.deepEqual(output, { output: '四五', truncated: true });
ws.emit({ type: 'exit', code: 2 });
ws.close();
assert.deepEqual(await target.prepare('terminal/wait_for_exit', { sessionId, terminalId }).run(signal), { exitCode: 2, signal: null });
await target.prepare('terminal/release', { sessionId, terminalId }).run(signal);
assert.throws(() => target.prepare('terminal/output', { sessionId, terminalId }), /Unknown ACP terminal/);
const operation = create.run(signal);
target.closeSession(sessionId);
await assert.rejects(operation, /closed before/);
const second = create.run(signal);
await new Promise(resolve => setImmediate(resolve));
ws.emit({ type: 'ready' });
const stopped = await second;
const stopParams = { sessionId, ...stopped };
const waiter = target.prepare('terminal/wait_for_exit', stopParams).run(signal);
await target.prepare('terminal/kill', stopParams).run(signal);
assert.deepEqual(await waiter, { exitCode: null, signal: null });
assert.equal((await target.prepare('terminal/output', stopParams).run(signal)).exitStatus.exitCode, null);
await target.prepare('terminal/release', stopParams).run(signal);
console.log('ACP environment: UTF-8 files, line ranges, environment command arguments, output truncation and terminal lifecycle');
