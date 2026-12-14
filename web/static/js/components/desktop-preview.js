import { api } from '../api.js';
import { t } from '../i18n.js';
import { hasCap } from '../store.js';
import { dialog, h } from '../util.js';

export function openDesktopPreview(env, openDesktop) {
  const host = h('div', { class: 'desktop-host', inert: true, 'aria-hidden': 'true' });
  const liveStatus = h('p', { class: 'preview-status', role: 'status' }, t('preview.connecting'));
  const frame = h('div', { class: 'preview-stage' }, host, liveStatus);
  let client;
  const setState = (state) => {
    const label = { connecting: 'connecting', connected: 'live', auth: 'auth' }[state] || 'unavailable';
    frame.dataset.state = state;
    liveStatus.textContent = t('preview.' + label);
    if (state === 'auth') client?.disconnect();
  };
  const close = () => d.close();
  const d = dialog({
    title: env.name, sub: t('preview.title'), wide: 'wide', className: 'desktop-preview', body: frame,
    buttons: [
      'sp', { text: t('common.close') },
      { text: t('envs.openDesktop'), accent: true, icon: 'screen', onClick: () => { close(); openDesktop(); } },
    ],
    onClose: () => {
      client?.disconnect();
      document.removeEventListener('visibilitychange', stopIfHidden);
    },
  });
  function stopIfHidden() {
    if (document.hidden) close();
  }
  document.addEventListener('visibilitychange', stopIfHidden);

  async function connect() {
    const { DESKTOP_CLIENTS } = await import('../pages/desktop.js');
    if (!d.root.isConnected) return;
    const resource = env.node_id ? 'nodes/' + encodeURIComponent(env.node_id) : 'envs/' + encodeURIComponent(env.id);
    const base = '/' + resource + '/desktop';
    if (hasCap(env, 'desktop.screen')) {
      client = new DESKTOP_CLIENTS.screen.Client(host, base + '?kind=screen', {
        toolbar: false, overlay: false, fit: true, fps: 2, quality: 40, scale: 0.5,
        viewOnly: true, autoReconnect: false,
      });
      client.on('status', ({ state }) => { if (state !== 'connected') setState(state); });
      client.on('frame', () => { if (frame.dataset.state !== 'connected') setState('connected'); });
    } else {
      client = new DESKTOP_CLIENTS.vnc.Client(host, base + '?kind=vnc', {
        bare: true, preview: true, onState: setState,
        getVNCCredentials: env.provider === 'macosvm' ? () => api('GET', base + '/credentials') : undefined,
      });
    }
    client.connect();
  }
  connect().catch(() => setState('error'));
  return close;
}
