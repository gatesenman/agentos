import { h } from '../util.js';
import { t } from '../i18n.js';
import { api } from '../api.js';
import { load, store, hasCap } from '../store.js';
import { cmd, page } from '../components/ui.js';
import { connectACP } from '../components/acp.js';
import { binaryLaunch } from '../components/acp-launcher.js';

const acp = key => t('acp.' + key);
const button = (key, onclick, cls = '') => h('button', {
  type: 'button', class: 'btn ' + cls, onclick, 'data-acp': key,
}, acp(key));
const field = (key, input) => h('label', { class: 'field' }, h('b', {}, acp(key)), input);
const json = value => JSON.stringify(value, null, 2);

function objectInput(input) {
  const value = JSON.parse(input.value || '{}');
  if (!value || Array.isArray(value) || typeof value !== 'object') throw new Error(acp('objectRequired'));
  return value;
}

function downloadLink(url) {
  try {
    const parsed = new URL(url);
    return parsed.protocol === 'https:' ? parsed.href : null;
  } catch { return null; }
}

export default {
  get title() { return acp('title'); },
  render(el, params) {
    let socket, sessionId, version, turn, launch, nativePackage, agents = [], activePrompt, disposed = false, managing = false;
    let sessionCaps = {}, resumeMethod, nextCursor, listing = false, currentMode;
    const messages = new Map(), requests = new Map(), tools = new Map(), plans = new Map();
    const env = h('select', { name: 'environment', required: true });
    const cwd = h('input', { name: 'cwd', required: true, placeholder: '/workspace', autocomplete: 'off' });
    const command = h('input', { name: 'command', required: true, autocomplete: 'off', oninput: () => {
      nativePackage = null;
      distribution.querySelectorAll('button[aria-pressed]').forEach(btn => btn.setAttribute('aria-pressed', 'false'));
    } });
    const args = h('input', { name: 'args', value: '[]', spellcheck: false });
    const vars = h('input', { name: 'env', type: 'password', autocomplete: 'off', value: '{}' });
    const mcp = h('textarea', { name: 'mcp', class: 'mono', rows: 2, spellcheck: false, placeholder: '[]' });
    const adapter = h('select', { name: 'adapter', 'aria-label': acp('registry'), onchange: chooseAdapter });
    const search = h('input', { type: 'search', placeholder: acp('search'), 'aria-label': acp('search'), oninput: drawAdapters });
    const distribution = h('div', { class: 'row wrap' });
    const registryStatus = h('span', { class: 'small muted', role: 'status' });
    const notice = h('span', { role: 'status', class: 'muted', 'data-acp': 'status' });
    const incoming = h('div', { class: 'acp-transcript', role: 'log', 'aria-label': acp('transcript') });
    const pendingRequests = h('div', { class: 'col' });
    const auth = h('div', { class: 'row wrap' });
    const trace = h('pre', { class: 'acp-trace' });
    const diagnostics = h('pre', { class: 'acp-trace' });
    const raw = h('textarea', { class: 'mono', spellcheck: false, rows: 3, 'aria-label': acp('rpc'), placeholder: '{"method":"session/list","id":"list","params":{}}' });
    const prompt = h('textarea', { rows: 3, placeholder: acp('prompt'), 'aria-label': acp('prompt') });
    const create = button('newSession', () => startSession('session/new'));
    const session = h('input', { placeholder: acp('sessionId'), 'aria-label': acp('sessionId') });
    const resume = button('resume', () => startSession(resumeMethod, session.value.trim()));
    const closeSession = button('closeSession', endSession);
    const list = button('listSessions', () => listSessions());
    const more = button('moreSessions', () => listSessions(nextCursor), 'sm');
    const history = h('div', { class: 'row wrap' });
    const config = h('div', { class: 'row wrap' });
    const legacyMode = h('select', { 'aria-label': acp('mode') });
    const modeField = field('mode', legacyMode);
    modeField.classList.add('acp-mode');
    modeField.hidden = true;
    const activity = h('div', { class: 'col acp-activity' });
    const cancel = button('cancelTurn', () => socket.send({ method: 'session/cancel', params: { sessionId } }));
    const disconnect = button('disconnect', () => socket?.close());
    const sendPrompt = h('button', { class: 'btn primary', type: 'submit', 'data-acp': 'send' }, acp('send'));
    const connectButton = h('button', { class: 'btn primary', type: 'submit', 'data-acp': 'connect' }, acp('connect'));
    const sendRaw = button('sendRPC', () => {
      try {
        const message = objectInput(raw);
        socket.send(message);
        if (message.method == null && requests.has(message.id)) removeRequest(message.id);
      } catch (error) { notice.textContent = error.message; }
    });
    const protocol = h('select', { name: 'protocol' },
      h('option', { value: '2' }, acp('autoVersion')), h('option', { value: '1' }, 'ACP v1'));
    const setup = h('form', { class: 'acp-setup', onsubmit: connect }, field('environment', env), field('cwd', cwd), field('version', protocol),
      field('command', command), field('args', args), field('variables', vars),
      h('div', { class: 'row wrap' }, connectButton, disconnect));
    const setupFields = [env, cwd, command, args, vars, adapter, search, protocol];
    const body = h('div', { class: 'acp-page' },
      h('section', { class: 'card acp-panel' }, h('h2', {}, acp('registry')),
        h('div', { class: 'acp-picker' }, search, h('label', { class: 'field' }, adapter)), registryStatus, distribution),
      h('section', { class: 'card acp-panel' }, h('h2', {}, acp('connection')), setup, notice, auth,
        h('details', {}, h('summary', {}, acp('mcpServers')), field('mcpServers', mcp))),
      h('section', { class: 'card acp-panel' }, h('h2', {}, acp('transcript')),
        h('div', { class: 'row wrap' }, create, list, session, resume, closeSession),
        history, modeField, config, incoming, activity, pendingRequests,
        h('form', { class: 'col', onsubmit: send }, prompt, h('div', { class: 'row wrap' }, sendPrompt, cancel))),
      h('details', { class: 'card acp-panel' }, h('summary', {}, acp('rpc')),
        trace, field('agentOutput', diagnostics), raw, sendRaw));
    el.append(page({ title: acp('title'), commands: [cmd({ icon: 'left', text: t('nav.templates'), onClick: () => { location.hash = '#/templates'; } })], body }).el);

    function refreshButtons() {
      for (const input of setupFields) input.disabled = !!socket;
      distribution.querySelectorAll('button').forEach(btn => { btn.disabled = !!socket; });
      connectButton.disabled = !!socket || !env.value;
      disconnect.disabled = !socket;
      create.disabled = !version || !!turn || managing;
      resume.disabled = create.disabled || !resumeMethod || !session.value.trim();
      closeSession.disabled = !sessionId || !sessionCaps.close || managing;
      list.disabled = !sessionCaps.list || listing;
      more.disabled = list.disabled;
      prompt.disabled = sendPrompt.disabled = !sessionId || !!turn || managing;
      cancel.disabled = !turn || managing;
      raw.disabled = sendRaw.disabled = !version;
    }

    function drawAdapters() {
      const selected = adapter.value;
      const q = search.value.trim().toLowerCase();
      const matches = agents.filter(a => a.id === selected ||
        [a.id, a.name, a.description].some(text => text?.toLowerCase().includes(q)));
      adapter.replaceChildren(h('option', { value: '' }, acp('custom')),
        ...matches.map(a => h('option', { value: a.id }, `${a.name} · ${a.version}`)));
      adapter.value = selected;
    }

    function chooseAdapter() {
      const selected = agents.find(a => a.id === adapter.value);
      const dist = selected?.distribution || {};
      distribution.replaceChildren();
      nativePackage = null;
      command.value = '';
      args.value = '[]';
      vars.value = '{}';
      for (const runner of ['npx', 'uvx']) {
        const pkg = dist[runner];
        if (!pkg?.package) continue;
        const name = runner === 'uvx' ? pkg.package.replace(/^([^@]+)@([\d].*)$/, '$1==$2') : pkg.package;
        const select = () => {
          nativePackage = null;
          distribution.querySelectorAll('button[aria-pressed]').forEach(btn => btn.setAttribute('aria-pressed', 'false'));
          command.value = runner;
          args.value = JSON.stringify([...(runner === 'npx' ? ['--yes'] : []), name, ...(pkg.args || [])]);
          vars.value = JSON.stringify(pkg.env || {});
        };
        if (!command.value) select();
        distribution.append(h('button', { type: 'button', class: 'btn sm', onclick: select }, runner));
      }
      for (const [platform, entry] of Object.entries(dist.binary || {})) {
        const href = downloadLink(entry.archive);
        if (!href) continue;
        const action = h('button', { type: 'button', class: 'btn sm', 'aria-pressed': 'false', onclick: () => {
          nativePackage = { agent: selected, entry, platform };
          distribution.querySelectorAll('button[aria-pressed]').forEach(btn => btn.setAttribute('aria-pressed', String(btn === action)));
          command.value = entry.cmd || '';
          args.value = JSON.stringify(entry.args || []);
          vars.value = JSON.stringify(entry.env || {});
        } }, platform);
        const link = h('a', { class: 'btn sm', href, target: '_blank', rel: 'noopener noreferrer',
          title: entry.sha256 ? `SHA-256 ${entry.sha256}` : platform }, acp('download'));
        distribution.append(h('span', { class: 'acp-platform' }, action, link));
      }
      if (dist.binary) distribution.append(h('span', { class: 'small muted' }, acp('binaryHint')));
    }

    function append(node) {
      incoming.append(node);
      incoming.scrollTop = incoming.scrollHeight;
    }

    function clearSessionView() {
      messages.clear();
      tools.clear();
      plans.clear();
      for (const section of [incoming, activity, config]) section.replaceChildren();
      showModes();
    }

    function showModes(modes) {
      modeField.hidden = !modes?.availableModes?.length;
      legacyMode.replaceChildren();
      if (modeField.hidden) return;
      for (const mode of modes.availableModes) {
        legacyMode.append(h('option', { value: mode.id, title: mode.description }, mode.name));
      }
      legacyMode.value = currentMode = modes.currentModeId;
    }

    legacyMode.addEventListener('change', async () => {
      const connection = socket, id = sessionId;
      if (!connection || !id) return;
      const selected = legacyMode.selectedOptions[0];
      legacyMode.disabled = true;
      try {
        await connection.request('session/set_mode', { sessionId: id, modeId: selected.value }, () => {
          if (selected.isConnected) legacyMode.value = currentMode = selected.value;
        });
      } catch (error) {
        if (socket === connection && sessionId === id && selected.isConnected) {
          notice.textContent = error.message;
          legacyMode.value = currentMode;
        }
      } finally { legacyMode.disabled = false; }
    });

    function showConfig(options) {
      config.replaceChildren();
      for (const option of options || []) {
        const configId = version === 2 ? option.configId : option.id;
        const boolean = option.type === 'boolean';
        if (!configId || (!boolean && option.type !== 'select')) continue;
        const choice = item => h('option', { value: item.value, title: item.description }, item.name);
        const control = boolean
          ? h('select', {}, h('option', { value: 'false' }, acp('off')), h('option', { value: 'true' }, acp('on')))
          : h('select', {}, (option.options || []).map(item => Array.isArray(item.options)
            ? h('optgroup', { label: item.name }, item.options.map(choice)) : choice(item)));
        control.value = String(option.currentValue);
        control.addEventListener('change', async () => {
          const connection = socket, id = sessionId;
          if (!connection || !id) return;
          const value = boolean ? control.value === 'true' : control.value;
          const params = { sessionId: id, configId, value };
          if (boolean || version === 2) params.type = boolean ? 'boolean' : 'id';
          control.disabled = true;
          try {
            await connection.request('session/set_config_option', params, result => {
              if (socket === connection && sessionId === id) showConfig(result.configOptions);
            });
          } catch (error) {
            if (socket === connection && sessionId === id) {
              notice.textContent = error.message;
              control.value = String(option.currentValue);
            }
          } finally { control.disabled = false; }
        });
        config.append(h('label', { class: 'field', title: option.description }, h('b', {}, option.name), control));
      }
    }

    function showActivity(update) {
      if (['tool_call', 'tool_call_update'].includes(update.sessionUpdate) && update.toolCallId) {
        const id = update.toolCallId;
        const entry = tools.get(id) || { row: h('div', { class: 'row wrap small' }) };
        if (Object.hasOwn(update, 'title')) entry.title = update.title;
        if (Object.hasOwn(update, 'status')) entry.status = update.status;
        entry.row.replaceChildren(h('b', {}, entry.title || id), h('span', { class: 'muted' }, entry.status || ''));
        if (!tools.has(id)) {
          tools.set(id, entry);
          activity.append(entry.row);
        }
      }
      if (update.sessionUpdate === 'plan_removed') {
        plans.get(update.planId)?.remove();
        plans.delete(update.planId);
        return;
      }
      const plan = update.sessionUpdate === 'plan' ? { type: 'items', planId: 'legacy', entries: update.entries } :
        update.sessionUpdate === 'plan_update' ? update.plan : null;
      if (!plan || !['items', 'markdown'].includes(plan.type)) return;
      const id = plan.planId;
      const row = plans.get(id) || h('details', {});
      if (!plans.has(id)) {
        plans.set(id, row);
        activity.append(row);
      }
      row.replaceChildren(h('summary', {}, acp('plan')), plan.type === 'markdown'
        ? h('pre', { class: 'acp-trace' }, plan.content)
        : h('ul', {}, (plan.entries || []).map(entry => h('li', {}, entry.content,
          h('span', { class: 'muted' }, ' · ' + entry.status)))));
    }

    function showUpdate({ sessionId: id, update }) {
      if (!update || id !== sessionId) return;
      if (update.sessionUpdate === 'state_update' && ['running', 'requires_action'].includes(update.state)) {
        turn ||= activePrompt ||= Symbol();
        refreshButtons();
      } else if (update.sessionUpdate === 'state_update' && update.state === 'idle') {
        turn = null;
        notice.textContent = update.stopReason || acp('ready');
        refreshButtons();
      }
      const kind = update.sessionUpdate;
      if (kind === 'config_option_update') showConfig(update.configOptions);
      if (kind === 'current_mode_update' && !modeField.hidden) legacyMode.value = currentMode = update.currentModeId;
      showActivity(update);
      if (!/^(agent|user)_message(_chunk)?$/.test(kind)) return;
      if (!Object.hasOwn(update, 'content')) return;
      const blocks = Array.isArray(update.content) ? update.content : [update.content];
      const text = blocks.filter(x => x?.type === 'text').map(x => x.text).join('');
      const key = update.messageId || activePrompt;
      if (!messages.has(key)) {
        const row = h('div', { class: kind.startsWith('user_') ? 'acp-message user' : 'acp-message' });
        messages.set(key, row);
        append(row);
      }
      const row = messages.get(key);
      row.textContent = (kind.endsWith('_chunk') ? row.textContent : '') + text;
      incoming.scrollTop = incoming.scrollHeight;
    }

    function removeRequest(id) {
      requests.get(id)?.remove();
      requests.delete(id);
    }

    function receive(message) {
      trace.textContent = (trace.textContent + json(message) + '\n').slice(-100000);
      if (message.method === 'session/update') showUpdate(message.params || {});
      if (message.method === '$/cancel_request') {
        const id = message.params?.requestId;
        if (requests.has(id)) {
          const permission = requests.get(id).dataset.method === 'session/request_permission';
          socket.send(permission ? { id, result: { outcome: { outcome: 'cancelled' } } } :
            { id, error: { code: -32800, message: 'Request cancelled' } });
          removeRequest(id);
        }
      }
      if (!message.method || message.id == null) return;
      const respond = value => {
        socket.send({ id: message.id, ...value });
        removeRequest(message.id);
      };
      const row = h('div', { class: 'alert warn acp-request', 'data-method': message.method },
        h('b', {}, message.params?.title || message.params?.toolCall?.title || message.method));
      requests.set(message.id, row);
      pendingRequests.append(row);
      if (message.method === 'session/request_permission') {
        const options = message.params?.options || [];
        row.append(h('div', { class: 'row wrap' }, options.map(({ name, optionId }) =>
          h('button', { class: 'btn sm', type: 'button', onclick: () => respond({ result: { outcome: { outcome: 'selected', optionId } } }) }, name)),
        button('reject', () => respond({ result: { outcome: { outcome: 'cancelled' } } }), 'sm')));
      } else {
        row.append(button('reject', () => respond({ error: { code: -32601, message: 'Method not supported' } }), 'sm'));
      }
    }

    async function connect(event) {
      event.preventDefault();
      if (socket) return;
      try {
        const argv = JSON.parse(args.value || '[]');
        const envVars = objectInput(vars);
        if (!Array.isArray(argv) || argv.some(a => typeof a !== 'string') || Object.values(envVars).some(v => typeof v !== 'string'))
          throw new Error(acp('invalidLaunch'));
        const invocation = nativePackage
          ? binaryLaunch(nativePackage.agent, nativePackage.entry, nativePackage.platform, argv, envVars)
          : { cmd: [command.value.trim(), ...argv], env: envVars };
        launch = { ...invocation, work_dir: cwd.value.trim() };
        notice.textContent = acp('connecting');
        trace.textContent = diagnostics.textContent = '';
        socket = connectACP(env.value, launch, {
          onMessage: receive,
          onDiagnostic: chunk => { diagnostics.textContent = (diagnostics.textContent + chunk).slice(-20000); },
          onClose: reason => {
            const wasReady = !!version;
            socket = sessionId = version = turn = null;
            sessionCaps = {};
            resumeMethod = nextCursor = null;
            listing = managing = false;
            history.replaceChildren();
            config.replaceChildren();
            showModes();
            auth.replaceChildren();
            for (const id of requests.keys()) removeRequest(id);
            if (reason || notice.textContent === acp('connecting') || wasReady) notice.textContent = reason || acp('disconnected');
            refreshButtons();
          },
        });
        const connection = socket;
        refreshButtons();
        await connection.opened;
        const requestedVersion = Number(protocol.value);
        const agentOS = { name: 'agentos', version: '1.0.0' };
        const initialize = protocolVersion => connection.request('initialize', protocolVersion === 1
          ? { protocolVersion, clientCapabilities: { session: { configOptions: { boolean: {} } } }, clientInfo: agentOS }
          : { protocolVersion, capabilities: {}, info: agentOS });
        let info;
        try {
          info = await initialize(requestedVersion);
        } catch (error) {
          if (requestedVersion !== 2 || error.code !== -32602 || socket !== connection) throw error;
          info = await initialize(1);
        }
        if (socket !== connection) return;
        if (![1, 2].includes(info?.protocolVersion) || info.protocolVersion > requestedVersion)
          throw new Error(`Unexpected ACP protocol version: ${info?.protocolVersion}`);
        version = info.protocolVersion;
        sessionCaps = version === 2
          ? { list: !!info.capabilities?.session, close: !!info.capabilities?.session }
          : info.agentCapabilities?.sessionCapabilities || {};
        resumeMethod = version === 2 ? 'session/resume' : info.agentCapabilities?.loadSession
          ? 'session/load' : sessionCaps.resume ? 'session/resume' : null;
        notice.textContent = `ACP v${version} · ${acp('ready')}`;
        for (const method of info.authMethods || []) {
          const id = version === 2 ? method.methodId : method.id;
          if (!id || method.type === 'terminal') continue;
          auth.append(h('button', { type: 'button', class: 'btn sm', onclick: async () => {
            try {
              await connection.request(version === 2 ? 'auth/login' : 'authenticate', { methodId: id });
              notice.textContent = acp('ready');
            } catch (error) { notice.textContent = error.message; }
          } }, method.name || id));
        }
        refreshButtons();
      } catch (error) {
        socket?.close();
        notice.textContent = error.message;
      }
    }

    async function listSessions(cursor) {
      const connection = socket;
      listing = true;
      refreshButtons();
      try {
        const result = await connection.request('session/list', { cwd: launch.work_dir, ...(cursor && { cursor }) });
        if (socket !== connection) return;
        if (!cursor) history.replaceChildren();
        more.remove();
        for (const item of result.sessions || []) {
          history.append(h('button', { type: 'button', class: 'btn sm', title: item.sessionId, onclick: () => {
            session.value = item.sessionId;
            refreshButtons();
          } }, item.title || item.sessionId));
        }
        nextCursor = result.nextCursor;
        if (nextCursor) history.append(more);
        if (!history.childElementCount) history.textContent = acp('noSessions');
      } catch (error) {
        if (socket === connection) notice.textContent = error.message;
      } finally {
        if (socket === connection) {
          listing = false;
          refreshButtons();
        }
      }
    }

    async function endSession() {
      const connection = socket;
      managing = true;
      refreshButtons();
      try {
        await connection.request('session/close', { sessionId });
        if (socket !== connection) return;
        sessionId = turn = null;
        config.replaceChildren();
        showModes();
        notice.textContent = acp('sessionClosed');
      } catch (error) {
        if (socket === connection) notice.textContent = error.message;
      } finally {
        if (socket === connection) {
          managing = false;
          refreshButtons();
        }
      }
    }

    async function startSession(method, id) {
      if (!socket || !version || !method || managing || turn) return;
      const connection = socket;
      managing = true;
      refreshButtons();
      try {
        const mcpServers = JSON.parse(mcp.value || '[]');
        if (!Array.isArray(mcpServers)) throw new Error(acp('arrayRequired'));
        clearSessionView();
        sessionId = id;
        activePrompt = Symbol();
        const params = { cwd: launch.work_dir, mcpServers, ...(id && { sessionId: id }) };
        if (version === 2 && method === 'session/resume') params.replayFrom = { type: 'start' };
        const result = await connection.request(method, params);
        if (socket !== connection) return;
        session.value = sessionId = result?.sessionId || id;
        if (result?.configOptions) showConfig(result.configOptions);
        if (version === 1 && !result?.configOptions?.some(option => option.category === 'mode')) showModes(result?.modes);
        notice.textContent = acp('ready');
      } catch (error) {
        if (socket === connection) {
          sessionId = turn = null;
          notice.textContent = error.message;
        }
      } finally {
        if (socket === connection) {
          managing = false;
          refreshButtons();
        }
      }
    }

    async function send(event) {
      event.preventDefault();
      const text = prompt.value.trim();
      if (!socket || !sessionId || !text || turn || managing) return;
      const connection = socket;
      const key = activePrompt = turn = Symbol();
      prompt.value = '';
      if (version === 1) append(h('div', { class: 'acp-message user' }, text));
      refreshButtons();
      try {
        const result = await connection.request('session/prompt', { sessionId, prompt: [{ type: 'text', text }] });
        if (version === 1 && turn === key) {
          turn = null;
          notice.textContent = result?.stopReason || acp('ready');
        }
      } catch (error) {
        if (socket !== connection) return;
        if (turn === key) turn = null;
        notice.textContent = error.message;
      }
      refreshButtons();
    }

    session.addEventListener('input', refreshButtons);
    drawAdapters();
    refreshButtons();
    const drawEnvs = () => {
      if (disposed) return;
      const envs = store.envs.filter(e => e.state === 'running' && hasCap(e, 'exec') && !e.legacy);
      env.replaceChildren(...envs.map(e => h('option', { value: e.id }, e.name)));
      if (envs.some(e => e.id === params?.query?.get('env'))) env.value = params.query.get('env');
      refreshButtons();
    };
    drawEnvs();
    if (!store.ready) load().then(drawEnvs).catch(error => { notice.textContent = error.message; });
    registryStatus.textContent = acp('loading');
    api('GET', '/acp/registry').then(index => {
      if (disposed) return;
      agents = index.agents || [];
      drawAdapters();
      registryStatus.textContent = t('acp.registryCount', { count: agents.length });
    }).catch(error => { registryStatus.textContent = error.message; });
    return () => { disposed = true; socket?.close(); };
  },
};
