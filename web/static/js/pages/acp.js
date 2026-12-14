import { h } from '../util.js';
import { t } from '../i18n.js';
import { api } from '../api.js';
import { load, store, hasCap } from '../store.js';
import { cmd, page } from '../components/ui.js';
import { connectACP } from '../components/acp.js';
import { binaryLaunch, terminalLaunch } from '../components/acp-launcher.js';
import { acpCommand, acpEnvironment, envMap, openACPTerminal } from '../components/acp-environment.js';
import { elicitationForm, elicitationURL } from '../components/acp-elicitation.js';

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
    let sessionCaps = {}, resumeMethod, nextCursor, listing = false, currentMode, clientEnv;
    let authTerminal, restart, authBusy = false, authCanReport = false, terminalLogin = false;
    const messages = new Map(), requests = new Map(), tools = new Map(), plans = new Map(), urlRequests = new Map();
    const requestAborts = new WeakMap();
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
    const externalRequests = h('div', { class: 'col acp-external-requests' });
    const auth = h('div', { class: 'row wrap' });
    const authStatus = h('div', { class: 'small muted', role: 'status' });
    const authPanel = h('div', { class: 'col acp-auth-panel' });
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
      h('section', { class: 'card acp-panel' }, h('h2', {}, acp('connection')), setup, notice, auth, authStatus, authPanel,
        h('details', {}, h('summary', {}, acp('mcpServers')), field('mcpServers', mcp))),
      h('section', { class: 'card acp-panel' }, h('h2', {}, acp('transcript')),
        h('div', { class: 'row wrap' }, create, list, session, resume, closeSession),
        history, modeField, config, incoming, activity, pendingRequests, externalRequests,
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
      if (kind === 'replay_complete') append(h('div', { class: 'small muted' }, acp('replayComplete')));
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
      const row = requests.get(id);
      if (row) requestAborts.get(row)?.abort();
      row?.remove();
      requests.delete(id);
    }

    function closeSessionView(id) {
      clientEnv.closeSession(id);
      for (const [requestId, row] of requests) {
        if (row.dataset.sessionId !== id) continue;
        cancelRequest(requestId);
      }
      for (const [key, row] of urlRequests) {
        if (row.dataset.sessionId !== id) continue;
        row.remove();
        urlRequests.delete(key);
      }
    }

    function cancelRequest(id) {
      const method = requests.get(id)?.dataset.method;
      if (!method) return;
      if (method === 'session/request_permission') socket.send({ id, result: { outcome: { outcome: 'cancelled' } } });
      else if (method === 'elicitation/create') socket.send({ id, result: { action: 'cancel' } });
      else socket.send({ id, error: { code: -32800, message: 'Request cancelled' } });
      removeRequest(id);
    }

    function serveEnvironment(message, operation, row, respond) {
      const connection = socket;
      const id = message.params.sessionId;
      const controller = new AbortController();
      requestAborts.set(row, controller);
      const perform = async () => {
        row.querySelectorAll('button').forEach(control => { control.disabled = true; });
        let render;
        if (message.method === 'terminal/create') {
          const output = h('pre', { class: 'acp-trace' });
          activity.append(h('details', {}, h('summary', {}, operation.confirm.cmd[0]), output));
          // Terminal output is plain text, including printable portions of escape sequences.
          render = value => { output.textContent = value.replace(/[\x00-\x08\x0b\x0c\x0e-\x1f\x7f-\x9f]/g, ''); };
        }
        try {
          const result = await operation.run(controller.signal, render);
          if (socket === connection && sessionId === id && requests.get(message.id) === row) respond({ result });
        } catch (error) {
          if (socket === connection && requests.get(message.id) === row) {
            respond({ error: { code: error.code || -32603, message: error.message } });
          }
        }
      };
      if (!operation.confirm) {
        perform();
        return;
      }
      const { env: variables, ...details } = operation.confirm;
      if (operation.outsideWorkspace) {
        row.append(h('span', { class: 'acp-request-preview small' }, t('acp.outsideWorkspace', { path: launch.work_dir })));
      }
      row.append(h('pre', { class: 'acp-trace acp-request-preview' }, json(details)));
      if (variables && Object.keys(variables).length) {
        row.append(h('details', { class: 'acp-request-preview' }, h('summary', {}, acp('variables')),
          h('pre', { class: 'acp-trace' }, json(variables))));
      }
      row.append(
        button('approve', perform, 'sm'),
        button('reject', () => respond({ error: { code: -32603, message: 'User declined access' } }), 'sm'));
    }

    function showElicitation(params, row, respond) {
      const reply = (action, content) => respond({ result: { action, ...(content !== undefined && { content }) } });
      const inSession = typeof params?.sessionId === 'string' && params.sessionId === sessionId && params.requestId == null;
      const inRequest = params?.sessionId == null && params?.toolCallId == null && socket.isPending(params?.requestId);
      if (typeof params?.message !== 'string' || (!inSession && !inRequest)) {
        respond({ error: { code: -32602, message: acp('invalidElicitation') } });
        return;
      }
      const actions = h('div', { class: 'row wrap' },
        button('reject', () => reply('decline'), 'sm'), button('dismiss', () => reply('cancel'), 'sm'));
      row.replaceChildren(h('b', {}, params.message));
      try {
        if (params.mode === 'form') {
          row.append(elicitationForm(params.requestedSchema, content => reply('accept', content)), actions);
        } else if (params.mode === 'url' && typeof params.elicitationId === 'string' &&
            params.elicitationId && !urlRequests.has(params.elicitationId) &&
            ![...requests.values()].some(request => request.dataset.elicitationId === params.elicitationId)) {
          const url = elicitationURL(params.url);
          row.dataset.elicitationId = params.elicitationId;
          const open = () => window.open(url.href, '_blank', 'noopener,noreferrer');
          row.append(h('pre', { class: 'acp-request-preview acp-trace' }, url.href),
            h('span', { class: 'acp-request-preview small muted' },
              url.hostname.split('.').some(label => label.startsWith('xn--'))
                ? acp('idnNotice') : t('acp.externalDomain', { host: url.host })));
          actions.prepend(button('openURL', () => {
            open();
            reply('accept');
            const key = params.elicitationId;
            const progress = h('div', { class: 'row wrap', 'data-session-id': params.sessionId },
              h('span', { class: 'small muted' }, t('acp.externalPending', { host: url.host })),
              button('openURL', open, 'sm'), button('dismiss', () => { progress.remove(); urlRequests.delete(key); }, 'sm'));
            urlRequests.set(key, progress);
            externalRequests.append(progress);
          }, 'sm primary'));
          row.append(actions);
        } else throw new Error(acp('invalidElicitation'));
        pendingRequests.append(row);
      } catch (error) {
        respond({ error: { code: -32602, message: error.message } });
      }
    }

    function receive(message) {
      const traceParams = message.params;
      const logged = traceParams && ['fs/write_text_file', 'terminal/create'].includes(message.method)
        ? { ...message, params: { ...traceParams, content: undefined, env: undefined } } :
        message.result?.authMethods ? { ...message, result: { ...message.result,
          authMethods: message.result.authMethods.map(method => ({ ...method, env: undefined })) } } : message;
      trace.textContent = (trace.textContent + json(logged) + '\n').slice(-100000);
      if (message.method === 'session/update') showUpdate(message.params || {});
      if (message.method === 'auth/status_update' && authCanReport) showAuthStatus(message.params);
      if (message.method === '$/cancel_request') cancelRequest(message.params?.requestId);
      if (message.method === 'elicitation/complete') {
        const key = message.params?.elicitationId;
        const row = urlRequests.get(key);
        if (row) {
          row.remove();
          urlRequests.delete(key);
          notice.textContent = acp('externalComplete');
        }
      }
      if (!message.method) {
        for (const [id, row] of requests) {
          if (row.parentRequest === message.id && row.parentRequest != null) cancelRequest(id);
        }
        return;
      }
      if (typeof message.method !== 'string' || message.id == null || requests.has(message.id)) return;
      const connection = socket;
      const respond = value => {
        if (socket === connection && requests.get(message.id) === row) {
          socket.send({ id: message.id, ...value });
          removeRequest(message.id);
        }
      };
      const row = h('div', { class: 'alert warn acp-request', 'data-method': message.method },
        h('b', {}, message.params?.title || message.params?.toolCall?.title || message.method));
      if (typeof message.params?.sessionId === 'string') row.dataset.sessionId = message.params.sessionId;
      if (message.method === 'elicitation/create') row.parentRequest = message.params?.requestId;
      requests.set(message.id, row);
      if (version === 1 && clientEnv.supports(message.method)) {
        try {
          if (!sessionId || message.params?.sessionId !== sessionId) {
            respond({ error: { code: -32602, message: 'ACP request does not belong to the current session' } });
            return;
          }
          const operation = clientEnv.prepare(message.method, message.params);
          if (operation.confirm) pendingRequests.append(row);
          serveEnvironment(message, operation, row, respond);
        } catch (error) {
          respond({ error: { code: error.code || -32603, message: error.message } });
        }
      } else if (version && message.method === 'elicitation/create') {
        showElicitation(message.params, row, respond);
      } else if (message.method === 'session/request_permission') {
        pendingRequests.append(row);
        const options = Array.isArray(message.params?.options) ? message.params.options.filter(Boolean) : [];
        row.append(h('div', { class: 'row wrap' }, options.map(({ name, optionId }) =>
          h('button', { class: 'btn sm', type: 'button', onclick: () => respond({ result: { outcome: { outcome: 'selected', optionId } } }) }, name)),
        button('reject', () => respond({ result: { outcome: { outcome: 'cancelled' } } }), 'sm')));
      } else if (message.method.startsWith('_')) {
        row.append(button('reject', () => respond({ error: { code: -32601, message: 'Method not supported' } }), 'sm'));
        pendingRequests.append(row);
      } else {
        respond({ error: { code: -32601, message: 'Method not supported' } });
      }
    }

    function showAuthStatus(status) {
      if (!status?.state) return;
      const label = { authenticated: 'signedIn', unauthenticated: 'signedOut', not_required: 'authNotRequired',
        unknown: 'authUnknown' }[status.state];
      const accounts = Array.isArray(status.accounts) ? status.accounts.map(account => account?.label).filter(Boolean) : [];
      authStatus.textContent = [label ? acp(label) : status.state, ...accounts].join(' · ');
    }

    async function runAuthRequest(method, params) {
      if (authBusy) return;
      const connection = socket;
      authBusy = true;
      try {
        await connection.request(method, params);
        if (socket !== connection) return;
        notice.textContent = method.endsWith('logout') ? acp('signedOut') : acp('signedIn');
        if (authCanReport) await connection.request('auth/status', {}, showAuthStatus);
      } catch (error) {
        if (socket === connection) notice.textContent = error.message;
      } finally {
        if (socket === connection) authBusy = false;
      }
    }

    function dismissAuthTerminal() {
      authTerminal?.destroy();
      authTerminal = null;
      authPanel.replaceChildren();
    }

    function confirmTerminalLogin(method) {
      if (authBusy) return;
      dismissAuthTerminal();
      const connection = socket;
      const terminalArgs = method.args ?? [];
      let variables;
      try {
        acpCommand(launch.cmd[0], terminalArgs);
        variables = envMap(method.env, version);
        if (nativePackage && Object.keys(variables).some(name => name.toUpperCase().startsWith('ACP_'))) {
          throw new Error(acp('reservedAuthEnv'));
        }
      } catch (error) {
        notice.textContent = error.message;
        return;
      }
      const dismiss = () => { authBusy = false; dismissAuthTerminal(); };
      const approve = button('approve', async () => {
        approve.disabled = true;
        authBusy = true;
        try {
          const { mountTerminal } = await import('../components/terminal.js');
          if (socket !== connection || !approve.isConnected || disposed) return;
          const login = { ...launch, ...terminalLaunch(launch, nativePackage?.platform, terminalArgs, variables) };
          const holder = h('div');
          authPanel.replaceChildren(holder, button('dismiss', dismiss, 'sm'));
          authTerminal = mountTerminal(holder, env.value, {
            open: (cols, rows) => openACPTerminal(env.value, { ...login, cols, rows }),
            onDisconnect: (code, failure) => {
              authBusy = false;
              if (socket !== connection) return;
              if (code !== 0) { notice.textContent = failure || acp('terminalLoginFailed'); return; }
              const restoreId = sessionId, restoreVersion = version;
              restart = () => connect(null, restoreId, restoreVersion);
              connection.close();
            },
          });
        } catch (error) {
          authBusy = false;
          if (socket === connection) notice.textContent = error.message;
        }
      }, 'sm primary');
      authPanel.append(h('b', {}, method.name), method.description ? h('p', { class: 'small muted' }, method.description) : null,
        h('pre', { class: 'acp-trace' }, json({ command: command.value, args: terminalArgs, env: variables })),
        h('div', { class: 'row wrap' }, approve, button('dismiss', dismiss, 'sm')));
    }

    async function connect(event, restoreId, preferredVersion) {
      event?.preventDefault();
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
        const target = store.envs.find(item => item.id === env.value);
        const commands = ['agentos-local', 'agentos-remote'].includes(target?.provider);
        const node = store.nodes.find(item => item.id === target?.node_id);
        terminalLogin = commands && (['linux', 'darwin'].includes(node?.os) ||
          node?.capabilities?.includes('exec.pty')) && !/\.(?:bat|cmd)$/i.test(command.value.trim());
        clientEnv = acpEnvironment(env.value, launch.work_dir, { files: hasCap(target, 'files'), commands });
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
            authStatus.replaceChildren();
            authBusy = authCanReport = false;
            dismissAuthTerminal();
            clientEnv.close();
            for (const id of requests.keys()) removeRequest(id);
            urlRequests.clear();
            externalRequests.replaceChildren();
            if (reason || notice.textContent === acp('connecting') || wasReady) notice.textContent = reason || acp('disconnected');
            refreshButtons();
            const resumeConnection = restart;
            restart = null;
            if (!disposed) resumeConnection?.();
          },
        });
        const connection = socket;
        refreshButtons();
        await connection.opened;
        const requestedVersion = preferredVersion ?? Number(protocol.value);
        const agentOS = { name: 'agentos', version: '1.0.0' };
        const elicitation = { form: {}, url: {} };
        const initialize = protocolVersion => connection.request('initialize', protocolVersion === 1
          ? { protocolVersion, clientCapabilities: { ...clientEnv.cap, elicitation,
            ...(terminalLogin && { auth: { terminal: true } }), session: { configOptions: { boolean: {} } } }, clientInfo: agentOS }
          : { protocolVersion, capabilities: { elicitation, ...(terminalLogin && { auth: { terminal: {} } }) }, info: agentOS });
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
        if (requestedVersion === 2 && info.protocolVersion === 1) {
          restart = () => connect(null, restoreId, 1);
          connection.close();
          return;
        }
        version = info.protocolVersion;
        sessionCaps = version === 2
          ? { list: !!info.capabilities?.session, close: !!info.capabilities?.session }
          : info.agentCapabilities?.sessionCapabilities || {};
        resumeMethod = version === 2 ? (sessionCaps.close ? 'session/resume' : null) : info.agentCapabilities?.loadSession
          ? 'session/load' : sessionCaps.resume ? 'session/resume' : null;
        notice.textContent = `ACP v${version} · ${acp('ready')}`;
        const authMethods = Array.isArray(info.authMethods) ? info.authMethods : [];
        for (const method of authMethods) {
          if (!method) continue;
          const id = version === 2 ? method.methodId : method.id;
          const type = method.type ?? (version === 1 ? 'agent' : '');
          if (!id || (type !== 'agent' && !(type === 'terminal' && terminalLogin))) continue;
          auth.append(h('button', { type: 'button', class: 'btn sm', title: method.description,
            onclick: () => type === 'terminal' ? confirmTerminalLogin(method) :
              runAuthRequest(version === 2 ? 'auth/login' : 'authenticate', { methodId: id }) }, method.name || id));
        }
        if (version === 2 ? authMethods.length : info.agentCapabilities?.auth?.logout) {
          auth.append(button('signOut', () => runAuthRequest(version === 2 ? 'auth/logout' : 'logout', {}), 'sm'));
        }
        authCanReport = version === 2 && info.capabilities?.auth?.status != null;
        if (authCanReport) connection.request('auth/status', {}, showAuthStatus).catch(error => {
          if (socket === connection) authStatus.textContent = error.message;
        });
        refreshButtons();
        if (restoreId && resumeMethod) await startSession(resumeMethod, restoreId);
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
        closeSessionView(sessionId);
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
        if (sessionId) closeSessionView(sessionId);
        clearSessionView();
        sessionId = id;
        activePrompt = Symbol();
        const params = { cwd: launch.work_dir, mcpServers, ...(id && { sessionId: id }) };
        if (version === 2 && method === 'session/resume') params.replayFrom = { type: 'start' };
        await connection.request(method, params, result => {
          sessionId = result?.sessionId || id;
          showConfig(result?.configOptions || []);
          if (version === 1 && !result?.configOptions?.some(option => option.category === 'mode')) showModes(result?.modes);
        });
        if (socket !== connection) return;
        session.value = sessionId || '';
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
        if (error.code === -32000 && !prompt.value) prompt.value = text;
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
