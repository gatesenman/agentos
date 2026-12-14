import { h } from '../util.js';
import { t } from '../i18n.js';

const invalidForm = () => Object.assign(new Error(t('acp.invalidElicitation')), { code: -32602 });
const choices = (schema, key) => {
  if (!Array.isArray(schema[key]) || !schema[key].length) throw invalidForm();
  const entries = key === 'enum' ? schema[key].map(value => ({ const: value, title: value })) : schema[key];
  if (entries.some(item => typeof item?.const !== 'string' || typeof item?.title !== 'string')) throw invalidForm();
  return entries;
};

function selector(entries, required, selected, multiple = false) {
  const field = h('select', { required, multiple });
  if (!multiple) field.append(h('option', { value: '' }, t('acp.chooseValue')));
  entries.forEach((entry, index) => {
    const option = h('option', { value: index, title: entry.description }, entry.title);
    field.append(option);
    option.selected = selected.includes(entry.const);
  });
  if (!multiple && !selected.length) field.value = '';
  return field;
}

function formField(schema, required) {
  const preset = schema.default;
  if (schema.type === 'boolean') {
    const field = selector([
      { const: false, title: t('common.no') }, { const: true, title: t('common.yes') },
    ], required, [preset]);
    if (typeof preset !== 'boolean') field.value = '';
    return { field, read: () => field.value === '' ? undefined : field.value === '1' };
  }
  if (schema.type === 'number' || schema.type === 'integer') {
    const field = h('input', { type: 'number', required, min: schema.minimum, max: schema.maximum,
      step: schema.type === 'integer' ? '1' : 'any', value: typeof preset === 'number' ? preset : '' });
    return { field, read: () => field.value === '' ? undefined : field.valueAsNumber };
  }
  if (schema.type === 'array') {
    const items = schema.items;
    if (!items || (items.type !== 'string' && Object.hasOwn(items, 'type'))) throw invalidForm();
    const entries = choices(items, items.type === 'string' ? 'enum' : 'anyOf');
    const field = selector(entries, false, Array.isArray(preset) ? preset : [], true);
    return { field, read: () => [...field.selectedOptions].map(option => entries[Number(option.value)].const),
      check: value => (!required && !value.length) ||
        (value.length >= (schema.minItems ?? 0) && value.length <= (schema.maxItems ?? Infinity)) };
  }
  if (schema.type !== 'string') return null;
  if ('oneOf' in schema && 'enum' in schema) throw invalidForm();
  if ('oneOf' in schema || 'enum' in schema) {
    const entries = choices(schema, 'oneOf' in schema ? 'oneOf' : 'enum');
    const field = selector(entries, required, [preset]);
    if (field.selectedIndex < 0) field.value = '';
    return { field, read: () => field.value === '' ? undefined : entries[Number(field.value)].const };
  }
  const formats = { email: 'email', uri: 'url', date: 'date' };
  const type = Object.hasOwn(formats, schema.format) ? formats[schema.format] : 'text';
  const field = h('input', { type, required, minlength: schema.minLength, maxlength: schema.maxLength,
    value: typeof preset === 'string' ? preset : '', autocomplete: 'off' });
  return { field, read: () => field.value || undefined,
    check: value => value === undefined || (
      [...value].length >= (schema.minLength ?? 0) && [...value].length <= (schema.maxLength ?? Infinity) &&
      (schema.format !== 'date-time' || (/^\d{4}-\d\d-\d\dT\d\d:\d\d:\d\d(?:\.\d+)?(?:Z|[+-]\d\d:\d\d)$/i.test(value) &&
        Number.isFinite(Date.parse(value))))
    ) };
}

export function elicitationForm(schema, onSubmit) {
  if (schema?.type !== 'object' || !schema.properties || typeof schema.properties !== 'object' ||
      Array.isArray(schema.properties) || (schema.required != null && !Array.isArray(schema.required))) throw invalidForm();
  const required = new Set(schema.required || []);
  if ([...required].some(key => !Object.hasOwn(schema.properties, key))) throw invalidForm();
  const form = h('form', { class: 'col acp-request-preview' });
  if (schema.title) form.append(h('b', {}, schema.title));
  if (schema.description) form.append(h('p', { class: 'small muted' }, schema.description));
  const fields = [];
  for (const [key, spec] of Object.entries(schema.properties)) {
    if (!spec || typeof spec !== 'object') throw invalidForm();
    const control = formField(spec, required.has(key));
    if (!control) {
      if (required.has(key)) throw invalidForm();
      continue;
    }
    const { field } = control;
    form.append(h('label', { class: 'field' }, h('b', {}, spec.title || key),
      spec.description ? h('span', { class: 'small muted' }, spec.description) : null, field));
    fields.push({ key, ...control, required: required.has(key) });
  }
  form.append(h('span', { class: 'small muted' }, t('acp.elicitationNoSecrets')),
    h('button', { class: 'btn sm primary', type: 'submit' }, t('acp.submitAnswer')));
  form.onsubmit = event => {
    event.preventDefault();
    const answers = [];
    let valid = true;
    for (const { key, field, read, check, required } of fields) {
      const value = read();
      const acceptable = (!required || value !== undefined) && (!check || check(value));
      field.setCustomValidity(acceptable ? '' : t('acp.invalidAnswer'));
      field.addEventListener('input', () => field.setCustomValidity(''), { once: true });
      valid &&= acceptable;
      if (value !== undefined && (required || !Array.isArray(value) || value.length)) answers.push([key, value]);
    }
    if (valid && form.reportValidity()) onSubmit(Object.fromEntries(answers));
    else form.reportValidity();
  };
  return form;
}

export function elicitationURL(url) {
  let parsed;
  try { parsed = new URL(url); } catch { throw invalidForm(); }
  if (parsed.protocol !== 'https:' || parsed.username || parsed.password) throw invalidForm();
  return parsed;
}
