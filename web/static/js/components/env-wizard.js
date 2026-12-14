// '新建虚拟电脑' wizard (owned by M6):
// 1 快速创建 machine presets (GET /env-presets → POST /envs {preset}) or custom provider
// → 2 schema form (+ test; advanced folded) → create (POST /envs, machine only — no stack install)
// → 3 done: open computer / install tools (POST /envs/{id}/stacks/.../install is separate).
import { h, icon, toast, dialog, copyText } from '../util.js';
import { api } from '../api.js';
import { t, getLang } from '../i18n.js';
import { store, subscribe, providers as loadProviders, presets as loadPresets } from '../store.js';
import { schemaForm, placeholder } from './ui.js';
import { GROUP_ORDER, groupLabel, kindIcon, capChip, joinPanel, envStatePill, canOpenDesktop, isProvisioning, provisionStageLabel } from './env-common.js';
import { logo, illustration } from './logos.js';

const CAT_ORDER = ['system', 'desktop', 'mobile', 'ai', 'agent', 'import', 'connect', 'advanced'];
function categoryOf(p) {
  if (p.category === 'ssh' || p.category === 'agentos') return 'connect';
  return CAT_ORDER.includes(p.category) ? p.category : 'advanced';
}

function methodOf(p) {
  if (p.config?.disk_image) return 'preinstalled';
  if (p.category === 'system') return 'install';
  if (p.category === 'import') return 'import';
  if (p.provider === 'ssh' || p.id === 'agentos-remote' || p.id === 'android-adb') return 'connect';
  if (p.provider === 'android-avd') return 'mobileImage';
  if (p.provider === 'iossim') return 'bootSimulator';
  if (p.provider === 'docker') return p.config?.image && !p.config.image.startsWith('localhost/') ? 'pull' : 'build';
  return 'create';
}

const RUNTIME_LABELS = {
  docker: 'Docker',
  hyperv: 'Hyper-V / WSL QEMU',
  macosvm: 'Tart · Apple Silicon',
  ssh: 'SSH',
  android: 'ADB',
  'android-avd': 'Android Emulator',
  iossim: 'Xcode Simulator',
  'agentos-local': 'AgentOS',
  'agentos-remote': 'AgentOS',
  virtualbox: 'VirtualBox',
};
const HOST_REQUIREMENTS = {
  docker: 'docker',
  hyperv: 'windows',
  macosvm: 'mac',
  ssh: 'ssh',
  android: 'adb',
  'android-avd': 'emulator',
  iossim: 'xcode',
  'agentos-remote': 'node',
};
const IMAGE_SOURCES = {
  'hyperv-ubuntu-preinstalled': 'Canonical',
  'hyperv-ubuntu-2404': 'Canonical',
  'hyperv-windows11': 'Microsoft Evaluation Center',
  'hyperv-fedora': 'Fedora Project',
  'macos-vm-ipsw': 'Apple',
};
const catalogPresets = (presets) => presets.filter((p) => !['hyperv-macos', 'virtualbox'].includes(p.id));
const isWin = /Win/i.test(navigator.userAgent) || navigator.platform === 'Win32';
const presetName = (p) => (getLang() === 'en' && p.name_en) || p.name;
const needsConfig = (p) => (p?.provider === 'ssh' && p.config?.host === '')
  || p?.config?.disk_image_path === '' || (p?.provider === 'android' && p.config?.serial === '')
  || (p?.provider === 'macosvm' && p.config?.template === '' && !p.config?.ipsw_path);
const presetDesc = (p) => {
  // Windows-first copy for local Agent OS presets (host screen, not Xvfb).
  if (isWin && (p.id === 'agentos-desktop' || p.id === 'agentos-windows')) return t('wiz.presetWinLocal');
  return (getLang() === 'en' && p.description_en) || p.description;
};


// Prefer a complete graphical desktop when opening the wizard.
function isAdvancedPreset(p) {
  return (p.tags || []).some((x) => x === '高级' || x === '终端' || /高级|终端/.test(String(x)));
}
function pickDefaultPreset(list, prePreset) {
  if (prePreset) {
    const hit = list.find((p) => p.id === prePreset);
    if (hit) return hit;
  }
  const system = list.find((p) => p.category === 'system' && p.available);
  if (system) return system;
  const preferred = ['docker-webtop', 'docker-desktop', 'docker-debian-desktop'];
  for (const id of preferred) {
    const hit = list.find((p) => p.id === id && p.available && !isAdvancedPreset(p));
    if (hit) return hit;
  }
  const recDesk = list.find((p) => p.available && !isAdvancedPreset(p)
    && (p.tags || []).includes('推荐') && ((p.tags || []).includes('桌面') || preferred.includes(p.id)));
  if (recDesk) return recDesk;
  return list.find((p) => p.available && !isAdvancedPreset(p)) || list.find((p) => p.available) || null;
}

export async function openEnvWizard({ provider: preType, preset: prePreset } = {}) {
  const stepsEl = h('div', { class: 'steps' });
  const content = h('div', { class: 'wiz-body' },
    h('div', { class: 'row muted', role: 'status' }, h('span', { class: 'spinner sm' }), t('wiz.loadingCatalog')));
  const d = dialog({ title: t('wiz.title'), sub: t('wiz.sub'), wide: 'xwide', className: 'wizard',
    body: h('div', {}, stepsEl, content), buttons: ['sp', { text: t('common.cancel'), id: 'cancel' }] });
  const [provs, presets] = await Promise.all([loadProviders().catch(() => []), loadPresets().catch(() => [])]);
  if (!d.root.isConnected) return;
  let presetList = catalogPresets(presets);
  let step = 1, prov = provs.find((p) => p.type === preType) || null, form = null, created = null;
  let mode = presetList.length && !preType ? 'quick' : 'custom';
  let preset = pickDefaultPreset(presetList, prePreset);
  let category = preset ? categoryOf(preset) : null, query = '';
  let formSeed = {}; // prefill for the custom form (from a preset)
  const name = h('input', { placeholder: t('wiz.namePh'), maxlength: 64, 'data-f': 'name' });
  const labels = h('input', { placeholder: 'team=ml, gpu=true', class: 'mono' });
  const nameErr = h('div', { class: 'err-msg' });
  const testOut = h('div');
  const presetDetails = h('aside', { class: 'preset-details', 'aria-label': t('wiz.details') });

  const STEPS = () => [t('wiz.s1'), t('wiz.s2'), t('wiz.s5')];
  function drawSteps() {
    stepsEl.replaceChildren(...STEPS().flatMap((s, i) => [i ? h('i', { class: i + 1 <= step ? 'done' : '' }) : null, h('span', { class: i + 1 === step ? 'on' : i + 1 < step ? 'done' : '' }, h('b', {}, i + 1 < step || (step === 3 && i === 2) ? icon('check') : String(i + 1)), s)]).filter(Boolean));
  }
  function show() {
    drawSteps();
    if (step === 1) step1(); else if (step === 2) step2(); else step4();
  }
  function modeSwitch() {
    if (!presetList.length) return null;
    const b = (id, ic, label) => h('button', { type: 'button', class: mode === id ? 'on' : '', 'aria-pressed': mode === id ? 'true' : 'false', 'data-mode': id, onclick: () => {
      if (mode === id) return;
      mode = id;
      show();
      content.querySelector(`[data-mode="${id}"]`)?.focus({ preventScroll: true });
    } }, icon(ic), label);
    return h('div', { class: 'seg wiz-mode' }, b('quick', 'zap', t('wiz.quick')), b('custom', 'sliders', t('wiz.custom')));
  }
  function step1() {
    if (mode === 'quick' && presetList.length) return stepQuick();
    stepCustom();
    const sw = modeSwitch(); if (sw) content.prepend(sw);
  }
  async function repairHyperVGroup() {
    try {
      toast('正在修复 Hyper-V Administrators 组成员…');
      const r = await api('POST', '/providers/hyperv/repair-group');
      toast(r.message || (r.ok ? '修复完成，请注销后重新登录' : '修复失败'), !r.ok);
      if (r.need_relogin) toast('请注销并重新登录 Windows，新组权限才会生效');
      presetList = await loadPresets(true).then(catalogPresets).catch(() => presetList);
      preset = presetList.find((p) => p.id === preset?.id) || null;
      stepQuick();
    } catch (e) {
      toast('修复失败：' + (e.message || e), true);
    }
  }
  function presetRow(p) {
    return h('button', { type: 'button', class: 'preset-select', 'data-preset': p.id,
      'aria-pressed': String(preset?.id === p.id), onclick: () => selectPreset(p) },
    logo(p.icon || p.provider, 26), h('span', { class: 'preset-row-text' },
      h('b', {}, presetName(p)), h('small', {}, t('wiz.method.' + methodOf(p)))),
    p.available ? null : h('span', { class: 'preset-blocked' }, t('wiz.unavailable')));
  }

  function selectPreset(p) {
    preset = p;
    category = categoryOf(p);
    for (const button of content.querySelectorAll('[data-preset]')) {
      button.setAttribute('aria-pressed', String(button.dataset.preset === p.id));
    }
    drawPresetDetails();
    setQuickButtons();
  }

  function openAlternative(p) {
    preset = p;
    category = categoryOf(p);
    query = '';
    stepQuick();
    content.querySelector(`[data-preset="${CSS.escape(p.id)}"]`)?.focus();
  }

  function stepQuick() {
    const order = CAT_ORDER.filter((g) => presetList.some((p) => categoryOf(p) === g));
    if (!order.includes(category)) category = order[0];
    const categoryName = (g) => t('wiz.cat.' + g);
    const list = h('div', { class: 'preset-list' });
    const heading = h('h4', { class: 'section-t', id: 'preset-panel-title', 'aria-live': 'polite' });
    function drawResults() {
      const words = query.trim().toLowerCase().split(/\s+/).filter(Boolean);
      const items = (words.length ? presetList.filter((p) => {
        const fields = [p.name, p.name_en, p.id, p.provider, RUNTIME_LABELS[p.provider],
          p.config?.image, p.config?.guest_os, IMAGE_SOURCES[p.id],
          categoryName(categoryOf(p)), t('wiz.method.' + methodOf(p)), ...(p.tags || [])];
        const haystack = fields.filter(Boolean).join(' ').toLowerCase();
        return words.every((word) => haystack.includes(word));
      }) : presetList.filter((p) => categoryOf(p) === category)).sort((a, b) => b.available - a.available);
      heading.textContent = words.length ? t('wiz.searchResults', { n: items.length }) : categoryName(category);
      if (!items.some((p) => p.id === preset?.id)) preset = null;
      list.replaceChildren(...(items.length ? items.map(presetRow) : [h('p', { class: 'muted preset-empty' }, t('wiz.noResults'))]));
      for (const button of categories.querySelectorAll('button')) {
        button.setAttribute('aria-pressed', String(!words.length && button.dataset.category === category));
      }
      drawPresetDetails();
      setQuickButtons();
    }
    const search = h('input', { type: 'search', class: 'preset-search', value: query,
      'aria-label': t('wiz.search'), placeholder: t('wiz.search'), oninput: (e) => {
        query = e.target.value;
        drawResults();
      } });
    const categories = h('nav', { class: 'preset-categories', 'aria-label': t('wiz.categories') },
      order.map((g) => h('button', { type: 'button', 'data-category': g, onclick: () => {
        category = g;
        query = search.value = '';
        if (preset && categoryOf(preset) !== category) preset = null;
        drawResults();
      } }, categoryName(g))));
    content.replaceChildren(h('div', { class: 'preset-toolbar' }, modeSwitch(), search),
      h('div', { class: 'preset-browser' }, categories,
        h('section', { class: 'preset-panel', 'aria-labelledby': 'preset-panel-title' }, heading, list),
        presetDetails));
    drawResults();
  }

  function drawPresetDetails() {
    const p = preset;
    if (!p) {
      presetDetails.replaceChildren(h('p', { class: 'muted preset-empty' }, t('wiz.selectPreset')));
      return;
    }
    const method = methodOf(p);
    const fallback = p.available && p.fallback_note;
    const poweredBy = p.provider === 'hyperv' && fallback ? 'QEMU · WSL' : RUNTIME_LABELS[p.provider] || p.provider;
    // Older servers may also append the fallback to the general note.
    const note = fallback
      ? (p.note === fallback ? '' : p.note?.replace(' · ' + fallback, ''))
      : p.note;
    const alt = presetList.find((candidate) => candidate.available && candidate.id === p.alt_preset);
    const facts = [['method', t('wiz.method.' + method)], ['runtime', poweredBy]];
    const host = HOST_REQUIREMENTS[p.provider];
    if (host) facts.push(['host', t('wiz.host.' + host)]);
    if (p.config?.cpus && p.config?.memory_mb) {
      facts.push(['resources', t('wiz.resourceValues', { cpu: p.config.cpus, memory: p.config.memory_mb / 1024 })]);
    }
    if (p.config?.disk_gb) facts.push(['disk', p.config.disk_gb + ' GB']);
    const source = IMAGE_SOURCES[p.id] || (method === 'pull' ? p.config.image : null)
      || (method === 'build' ? t('wiz.source.bundled') : null)
      || (method === 'mobileImage' ? t('wiz.source.android') : null);
    if (source) facts.push(['image', source]);
    const details = h('div', {},
      h('h4', {}, presetName(p)),
      h('p', { class: 'preset-desc' }, presetDesc(p)),
      h('dl', { class: 'preset-facts' }, facts.flatMap(([label, value]) => [h('dt', {}, t('wiz.' + label)), h('dd', {}, value)])),
      p.available ? null : h('div', { class: 'alert warn' }, icon('alert'), h('span', {}, p.reason || t('wiz.unavailable'))),
      note ? h('p', { class: 'preset-note' }, note) : null,
      h('div', { class: 'preset-actions' },
        p.can_repair_group ? h('button', { type: 'button', class: 'btn sm', 'data-repair': 'hyperv-group', onclick: repairHyperVGroup }, t('wiz.repairHyperV')) : null,
        !p.available && p.help_url && !/evalcenter|download-windows|releases\.ubuntu|fedoraproject\.org\/.*iso/i.test(p.help_url)
          ? h('a', { href: p.help_url, target: '_blank', rel: 'noopener', onclick: (e) => { if (window.agentosOpenExternal) { e.preventDefault(); window.agentosOpenExternal(p.help_url); } } }, t('wiz.help')) : null,
        !p.available && alt ? h('button', { type: 'button', class: 'link-row', 'data-alt': alt.id, onclick: () => openAlternative(alt) }, t('wiz.altUse', { name: presetName(alt) })) : null));
    presetDetails.replaceChildren(details);
  }
  function customizePreset() {
    if (!preset?.available) return;
    prov = provs.find((p) => p.type === preset.provider) || null;
    if (!prov) { toast(t('wiz.noProvider'), true); return; }
    formSeed = { ...(preset.config || {}) }; form = null; name.value = ''; step = 2; show();
  }
  let busy = false;
  function quickAction() {
    const configure = needsConfig(preset);
    const method = preset ? methodOf(preset) : null;
    const action = configure ? 'wiz.configureAction'
      : method === 'install' ? 'wiz.installSystem'
      : method === 'preinstalled' || method === 'mobileImage' ? 'wiz.downloadStart'
      : method === 'connect' ? 'wiz.connectAction' : 'wiz.create';
    return { text: t(busy ? 'wiz.creating' : action), accent: true,
      icon: busy ? null : configure ? 'right' : 'plus', id: 'quick-create', disabled: !preset?.available || busy,
      onClick: async () => { await quickCreate(); return false; } };
  }
  function setCreatingUI(on) {
    busy = on;
    content.inert = on;
    setQuickButtons();
  }
  function setQuickButtons() {
    d.setButtons([
      { text: t('wiz.customize'), icon: 'edit', id: 'customize', disabled: !preset?.available || needsConfig(preset) || busy, onClick: () => { customizePreset(); return false; } }, 'sp',
      { text: t('common.cancel'), id: 'cancel', disabled: busy },
      quickAction()]);
  }
  async function quickCreate() {
    if (busy) { toast(t('wiz.createBusy')); return; }
    if (!preset) { toast(t('wiz.selectPreset'), true); return; }
    if (!preset.available) { toast(preset.reason || t('wiz.unavailable'), true); return; }
    if (needsConfig(preset)) { customizePreset(); return; }
    setCreatingUI(true);
    toast(t('wiz.creatingHint'));
    const ac = typeof AbortController !== 'undefined' ? new AbortController() : null;
    const timer = ac ? setTimeout(() => ac.abort(), 90000) : null;
    try {
      created = await api('POST', '/envs', { preset: preset.id }, ac ? { signal: ac.signal } : undefined);
      prov = provs.find((p) => p.type === preset.provider) || { type: preset.provider, name: presetName(preset) };
      content.inert = false;
      busy = false;
      step = 3; show();
    } catch (e) {
      const msg = (e && e.name === 'AbortError') ? t('wiz.createTimeout') : (e.message || String(e));
      toast(msg, true);
      setCreatingUI(false);
    } finally {
      if (timer) clearTimeout(timer);
    }
  }
  function stepCustom() {
    if (!provs.length) {
      content.replaceChildren(placeholder('🧩', t('wiz.noProviders'), store.providersMissing ? t('wiz.noProvidersHint') : ''));
      d.setButtons(['sp', { text: t('common.close'), id: 'cancel' }]);
      // Legacy servers: a remote Agent OS can still join with the node token.
      api('GET', '/settings/node-token').then(({ token }) => {
        if (!token || !content.isConnected) return;
        const c = `agentos node --server ${location.origin} --token ${token}`;
        content.append(h('div', { class: 'card', style: 'margin-top:8px' }, h('div', { class: 'card-h' }, h('h3', {}, t('wiz.legacyJoin'))),
          h('p', { class: 'muted small', style: 'margin:0 0 8px' }, t('settings.addNodeD')),
          h('div', { class: 'code-row' }, h('pre', { class: 'code selectable', style: 'flex:1;margin:0;white-space:pre-wrap;word-break:break-all' }, c),
            h('button', { type: 'button', class: 'btn sm', onclick: () => copyText(c) }, icon('copy'), t('join.copy')))));
      }).catch(() => {});
      return;
    }
    const groups = new Map();
    for (const p of provs) { const g = p.group || 'other'; if (!groups.has(g)) groups.set(g, []); groups.get(g).push(p); }
    const order = [...groups.keys()].sort((a, b) => ((GROUP_ORDER.indexOf(a) + 1 || 99) - (GROUP_ORDER.indexOf(b) + 1 || 99)));
    content.replaceChildren(...order.flatMap((g) => [h('div', { class: 'section-t' }, groupLabel(g)),
      h('div', { class: 'gallery' }, groups.get(g).map((p) => h('button', { type: 'button', class: 'gcard' + (prov?.type === p.type ? ' on' : ''), 'data-provider': p.type,
        onclick: () => { prov = p; form = null; formSeed = {}; show(); }, ondblclick: () => { prov = p; form = null; formSeed = {}; step = 2; show(); } },
      h('div', { class: 'gt' }, logo(p, 32), h('b', {}, p.name)),
      h('div', { class: 'gd' }, p.description || ''),
      h('div', { class: 'gf' }, (p.capabilities || []).filter((c) => !c.startsWith('desktop.') || true).slice(0, 6).map((c) => capChip(c))))))]));
    d.setButtons(['sp', { text: t('common.cancel'), id: 'cancel' }, { text: t('wiz.next'), accent: true, id: 'next', disabled: !prov, onClick: () => { step = 2; show(); return false; } }]);
  }
  function step2() {
    const importingDisk = formSeed.disk_image_path === '';
    if (!form) {
      let schema = prov.config_schema || {};
      if (importingDisk) {
        const properties = { ...schema.properties };
        for (const key of ['iso_path', 'iso_url', 'disk_image', 'disk_gb', 'unattended', 'language', 'install_proxy', 'guest_user', 'enable_vnc', 'vnc_port', 'rdp_port']) {
          delete properties[key];
        }
        schema = { ...schema, properties, required: [...(schema.required || []), 'disk_image_path'] };
      }
      form = schemaForm(schema, formSeed);
    }
    if (!name.value) name.value = suggestName(preset && formSeed !== null && preset.provider === prov.type && Object.keys(formSeed).length ? preset.base_name : (prov.type === 'agentos-local' ? t('wiz.defNameLocal') : prov.name));
    content.replaceChildren(
      h('div', { class: 'wiz-prov' }, logo(prov, 40),
        h('div', { class: 'grow' }, h('b', {}, importingDisk ? presetName(preset) : prov.name),
          h('div', { class: 'small muted' }, importingDisk ? presetDesc(preset) : prov.description || '')),
        h('button', { type: 'button', class: 'btn sm subtle', onclick: () => { step = 1; show(); } }, icon('edit'), t('wiz.change'))),
      h('div', { class: 'form' },
        h('div', { class: 'field' }, h('label', {}, t('wiz.name'), h('span', { class: 'req' }, ' *')), name, nameErr),
        h('div', { class: 'field' }, h('label', {}, t('wiz.labels')), labels, h('div', { class: 'hint' }, t('wiz.labelsHint')))),
      h('div', { class: 'section-t' }, t('wiz.config')), form.el, testOut);
    d.setButtons([
      { text: t('wiz.test'), icon: 'plug', id: 'test', onClick: async () => { await testConn(); return false; } }, 'sp',
      { text: t('wiz.back'), id: 'back', onClick: () => { step = 1; show(); return false; } },
      { text: busy ? t('wiz.creating') : t('wiz.create'), accent: true, icon: busy ? null : 'plus', id: 'create2', disabled: busy, onClick: async () => { if (!validate2()) return false; await create(); return false; } }]);
    setTimeout(() => name.focus());
  }
  function suggestName(base) { // "<base> N", first free N (server does the same when name is omitted)
    const used = new Set(store.envs.map((e) => e.name));
    for (let i = 1; ; i++) if (!used.has(`${base} ${i}`)) return `${base} ${i}`;
  }
  function validate2() {
    const ok1 = !!name.value.trim(); nameErr.textContent = ok1 ? '' : t('form.err.name'); name.classList.toggle('invalid', !ok1); name.closest('.field').classList.toggle('has-err', !ok1);
    const ok2 = form.validate();
    if (!ok1) name.focus(); else if (!ok2) content.querySelector('.has-err input, .has-err select, .has-err textarea')?.focus();
    return ok1 && ok2;
  }
  async function testConn() {
    if (!form.validate()) return;
    testOut.replaceChildren(h('div', { class: 'alert info' }, h('span', { class: 'spinner sm' }), t('wiz.testing')));
    try {
      const r = await api('POST', `/providers/${encodeURIComponent(prov.type)}/test`, { config: form.value() });
      testOut.replaceChildren(h('div', { class: 'alert ok', 'data-test': 'ok' }, icon('check'), t('wiz.testOk') + (r?.message ? ' · ' + r.message : '')));
    } catch (e) {
      testOut.replaceChildren(h('div', { class: 'alert err', 'data-test': 'err' }, icon('alert'), t('wiz.testFail', { msg: e.message })));
    }
  }
  async function create() {
    if (busy) { toast(t('wiz.createBusy')); return false; }
    const lab = {};
    for (const p of labels.value.split(/[,，\n]/)) { const [k, ...v] = p.split('='); if (k.trim()) lab[k.trim()] = v.join('=').trim(); }
    const body = { name: name.value.trim(), provider: prov.type, config: form.value(), labels: lab };
    // 0.1.3+: create provisions the machine only; tools install is a separate step.
    busy = true;
    d.setButtons([
      { text: t('wiz.test'), icon: 'plug', id: 'test', disabled: true, onClick: async () => false }, 'sp',
      { text: t('wiz.back'), id: 'back', disabled: true, onClick: () => false },
      { text: t('wiz.creating'), accent: true, id: 'create2', disabled: true, onClick: async () => false }]);
    toast(t('wiz.creatingHint'));
    const ac = typeof AbortController !== 'undefined' ? new AbortController() : null;
    const timer = ac ? setTimeout(() => ac.abort(), 90000) : null;
    try {
      created = await api('POST', '/envs', body, ac ? { signal: ac.signal } : undefined);
      busy = false;
      step = 3; show(); return false;
    } catch (e) {
      const msg = (e && e.name === 'AbortError') ? t('wiz.createTimeout') : (e.message || String(e));
      toast(msg, true);
      busy = false;
      step2();
      return false;
    } finally {
      if (timer) clearTimeout(timer);
    }
  }
  async function step4() {
    const status = h('span');
    const sum = h('div', { class: 'sum' },
      h('span', {}, t('wiz.sumName')), h('b', {}, created.name),
      h('span', {}, t('wiz.sumType')), h('span', { class: 'row', style: 'gap:8px;flex-wrap:nowrap' }, logo(prov || created, 18),
        created.provider === 'docker' ? t('wiz.dockerContainer') : (prov && prov.name) || created.provider),
      h('span', {}, t('wiz.sumState')), status);
    const join = h('div', { class: 'join-slot', style: 'width:100%' });
    const result = h('div', { 'aria-live': 'polite' });
    const diagnostics = h('div', { hidden: true });
    content.replaceChildren(h('div', { class: 'wiz-done', 'data-step': 'done' }, result, diagnostics, sum, join));
    const openCreated = (e) => {
      e = store.envs.find((x) => x.id === e.id) || e;
      location.assign('#/envs/' + encodeURIComponent(e.id) + (canOpenDesktop(e) ? '/desktop' : ''));
    };
    const goInstall = () => {
      const c = created; d.close(c);
      setTimeout(() => { location.assign('#/templates?env=' + encodeURIComponent(c.id)); });
      return false;
    };
    let last, retryBase;
    const renderStatus = () => {
      const observed = store.envs.find((x) => x.id === created.id);
      const e = (observed !== retryBase && observed) || created;
      if (e === last) return;
      last = e;
      const provisioning = isProvisioning(e);
      const failed = e.state === 'error';
      const waitingForISO = !provisioning && e.provider === 'hyperv' && (e.config?.needs_iso === true || e.config?.needs_iso === 'true');
      const ready = !failed && !provisioning && !waitingForISO;
      const desktop = canOpenDesktop(e) && !waitingForISO;
      const retry = !e.busy && e.retry_provision && (!waitingForISO || !e.config?.iso_path);
      const error = e.error || e.status?.message;
      const dockerError = failed && e.provider === 'docker' && error;
      result.replaceChildren(
        ...(ready ? [illustration('done')] : []),
        h('h3', {}, t(provisioning ? 'wiz.creating' : waitingForISO ? 'vm.downloadPaused' : ready ? 'wiz.doneTitle' : 'wiz.doneFailed')),
        h('p', {}, provisioning ? provisionStageLabel(e)
          : waitingForISO ? (e.config?.notes || t('desk.hypervNeedsISO'))
          : failed ? (!dockerError && error) || t('wiz.doneFailedHint') : t('wiz.doneMsg', { name: created.name })),
        ...(failed && e.provision_stage ? [h('p', { class: 'small muted' }, provisionStageLabel(e))] : []));
      diagnostics.hidden = !dockerError;
      diagnostics.replaceChildren(...(dockerError ? [h('details', { class: 'small' },
        h('summary', {}, t('wiz.dockerErrorDetails')), h('p', { class: 'selectable' }, error))] : []));
      status.replaceChildren(envStatePill(e));
      d.setButtons([
        { text: t('wiz.doneAnother'), id: 'another', onClick: () => { d.close(e); setTimeout(() => openEnvWizard()); return false; } },
        { text: t('wiz.doneInstall'), id: 'install-tools', icon: 'install', disabled: !ready || e.state !== 'running' || !(e.capabilities || []).includes('exec'), onClick: goInstall },
        'sp',
        { text: t(desktop ? 'envs.openDesktop' : 'wiz.doneDetails'), accent: !retry, id: 'done', icon: desktop ? 'screen' : 'right', onClick: () => { d.close(e); setTimeout(() => openCreated(e)); return false; } },
        ...(retry ? [{ text: t('vm.retryProvision'), accent: true, id: 'retry-provision', icon: 'play', onClick: async () => {
          const before = store.envs.find((x) => x.id === e.id);
          try {
            created = await api('POST', `/envs/${encodeURIComponent(e.id)}/start`);
            retryBase = before;
            renderStatus();
          } catch (error) { toast(error.message, true); }
          return false;
        } }] : [])]);
    };
    renderStatus();
    const unsubscribe = subscribe(renderStatus);
    d.done.then(unsubscribe);
    if (prov.type !== 'agentos-remote') return;
    join.replaceChildren(h('div', { class: 'row', style: 'justify-content:center' }, h('span', { class: 'spinner sm' }), t('wiz.joinLoading')));
    try { const j = await api('POST', `/envs/${encodeURIComponent(created.id)}/join`); join.replaceChildren(h('div', { class: 'card', style: 'text-align:left;margin:8px 0 0' }, h('div', { class: 'card-h' }, h('h3', {}, icon('link'), t('join.title'))), joinPanel(j))); }
    catch (x) { join.replaceChildren(h('div', { class: 'alert err' }, icon('alert'), x.message)); }
  }
  if (prov) step = 2;
  const focusCatalog = step === 1 && mode === 'quick' && d.foot.contains(document.activeElement);
  show();
  if (focusCatalog) content.querySelector('.preset-search')?.focus();
  await d.done;
  return created;
}

export async function showJoinDialog(env) {
  const body = h('div', {}, h('div', { class: 'row' }, h('span', { class: 'spinner sm' }), t('wiz.joinLoading')));
  const d = dialog({ title: t('join.title'), sub: env.name, wide: true, body, buttons: ['sp', { text: t('common.close'), accent: true, id: 'close' }] });
  try { body.replaceChildren(joinPanel(await api('POST', `/envs/${encodeURIComponent(env.id)}/join`))); }
  catch (e) { body.replaceChildren(h('div', { class: 'alert err' }, icon('alert'), e.message)); }
  return d.done;
}
