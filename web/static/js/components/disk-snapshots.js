import { api } from '../api.js';
import { t } from '../i18n.js';
import { confirmDialog, dialog, fmtTime, h, icon, toast } from '../util.js';

export function openDiskSnapshots(env) {
  const stopped = env.state === 'stopped' && !env.busy;
  const body = h('div', {});
  const d = dialog({ title: t('snapshots.title'), sub: env.name, wide: 'wide', body, buttons: ['sp', { text: t('common.close') }] });
  body.append(h('p', { class: 'muted' }, t(stopped ? 'snapshots.hint' : 'snapshots.stop')));
  if (!stopped) return;

  const base = '/envs/' + encodeURIComponent(env.id) + '/snapshots';
  const name = h('input', { required: true, maxlength: 80, placeholder: t('snapshots.name'), 'aria-label': t('snapshots.name') });
  const list = h('div', { class: 'col snapshot-list', 'aria-live': 'polite' });
  const create = h('form', { class: 'row', onsubmit: (e) => {
    e.preventDefault();
    const value = name.value.trim();
    if (value) run('POST', base, { name: value }, () => { name.value = ''; });
  } }, name, h('button', { class: 'btn accent', type: 'submit' }, t('snapshots.create')));
  const controls = h('fieldset', { class: 'snapshot-controls' }, create, list);
  body.append(controls);

  let busy = false;
  async function load() {
    try {
      const snapshots = await api('GET', base);
      snapshots.sort((a, b) => b.created_at.localeCompare(a.created_at));
      list.replaceChildren(...(snapshots.length ? snapshots.map(row) : [h('p', { class: 'muted' }, t('snapshots.empty'))]));
    } catch (error) {
      list.replaceChildren(h('div', { class: 'alert err', role: 'alert' }, error.message));
    }
  }

  function row(snapshot) {
    const url = base + '/' + encodeURIComponent(snapshot.name);
    const ask = async (action) => {
      const ok = await confirmDialog({
        title: t('snapshots.' + action), message: t('snapshots.' + action + 'Confirm', { name: snapshot.name }),
        danger: true, okText: t('snapshots.' + action),
      });
      if (ok && d.root.isConnected) run(action === 'restore' ? 'POST' : 'DELETE', action === 'restore' ? url + '/restore' : url);
    };
    return h('div', { class: 'row snapshot-row' }, h('div', { class: 'grow' },
      h('b', {}, snapshot.name), h('div', { class: 'muted small' }, fmtTime(snapshot.created_at))),
      h('button', { class: 'btn sm', onclick: () => ask('restore') }, t('snapshots.restore')),
      h('button', { class: 'btn sm icon-only', title: t('snapshots.delete'), 'aria-label': t('snapshots.delete'), onclick: () => ask('delete') }, icon('trash')));
  }

  async function run(method, url, data, onSuccess) {
    if (busy) return;
    busy = true;
    controls.disabled = true;
    try {
      await api(method, url, data);
      onSuccess?.();
      if (d.root.isConnected) {
        toast(t('snapshots.updated'));
        await load();
      }
    } catch (error) {
      toast(error.message, true);
    } finally {
      busy = false;
      controls.disabled = false;
    }
  }
  list.replaceChildren(h('div', { class: 'spinner sm', role: 'status', 'aria-label': t('snapshots.loading') }));
  controls.disabled = true;
  load().finally(() => { controls.disabled = false; });
}
