'use strict';
const $ = id => document.getElementById(id);
const state = {
  actor: localStorage.getItem('firefly.actor') || '',
  users: [],
  groups: [],
  group: null,
  members: [],
  expenses: [],
  settlements: [],
  editing: null,
  pendingGroup: null,
  stale: false
};
const node = (tag, text, className) => {
  const element = document.createElement(tag);
  if (text !== undefined) element.textContent = text;
  if (className) element.className = className;
  return element;
};
const money = value => {
  const amount = BigInt(value);
  const absoluteAmount = amount < 0n ? -amount : amount;
  const dollars = absoluteAmount / 100n;
  const remainingCents = String(absoluteAmount % 100n).padStart(2, '0');
  return `${amount < 0n ? '-' : ''}$${dollars}.${remainingCents}`;
};

function cents(value) {
  if (!/^\d+(\.\d{1,2})?$/.test(value.trim())) throw Error('Use a positive amount with at most two decimal places.');
  const [dollars, fractionalPart = ''] = value.trim().split('.');
  const amount = BigInt(dollars) * 100n + BigInt(fractionalPart.padEnd(2, '0'));
  if (amount <= 0n || amount > 9000000000000n) {
    throw Error('Amount is outside the supported range.');
  }
  return Number(amount);
}
const decimal = n => (Number(n) / 100).toFixed(2);
const localDate = value => {
  const date = value ? new Date(value) : new Date();
  const localTime = date - date.getTimezoneOffset() * 60000;
  return new Date(localTime).toISOString().slice(0, 16);
};

function notice(text, error = false) {
  const dialog = document.querySelector('dialog[open]');
  if (dialog) {
    let alert = dialog.querySelector('.form-error');
    if (!alert) {
      alert = node('p', undefined, 'form-error');
      alert.setAttribute('role', 'alert');
      dialog.prepend(alert);
    }
    alert.textContent = error ? text : '';
  }
  $('notice').hidden = false;
  $('notice').textContent = text;
  $('notice').className = error ? 'error' : '';
}

function saved() {
  state.stale = true;
  notice('Saved. This screen is now stale — choose Refresh data to see current lists and balances.');
}

async function api(path, method = 'GET', data, tag) {
  const headers = {};
  if (state.actor) headers['X-Dev-User-ID'] = state.actor;
  if (data !== undefined) headers['Content-Type'] = 'application/json';
  if (tag) headers['If-Match'] = `"${tag}"`;
  const res = await fetch('/api/v1' + path, {
    method,
    headers,
    body: data === undefined ? undefined : JSON.stringify(data)
  });
  if (!res.ok) {
    const p = await res.json().catch(() => ({
      detail: 'Request failed'
    }));
    throw Error(p.detail || p.title || `HTTP ${res.status}`);
  }
  return res.status === 204 ? null : res.json();
}

async function all(path) {
  let out = [],
    offset = 0;
  for (;;) {
    const r = await api(`${path}?limit=100&offset=${offset}`);
    out = out.concat(r.data);
    if (r.data.length < 100) return out;
    offset += 100;
  }
}

function button(text, fn, cls = 'secondary') {
  const b = node('button', text, cls);
  b.type = 'button';
  b.addEventListener('click', () => run(b, fn));
  return b;
}

async function run(el, fn) {
  el.disabled = true;
  try {
    await fn();
  } catch (e) {
    notice(e.message, true);
  } finally {
    el.disabled = false;
  }
}

function form(id, fn) {
  $(id).addEventListener('submit', e => {
    e.preventDefault();
    run(e.submitter || $(id).querySelector('button'), () => fn(new FormData(e.target)));
  });
}

function selectUsers(select, selected, activeOnly = true) {
  select.replaceChildren();
  const rows = activeOnly ? state.members.filter(x => x.status === 'active').map(x => ({
    id: x.user_id,
    display_name: x.display_name
  })) : state.users;
  for (const u of rows) {
    const o = node('option', u.display_name);
    o.value = u.id;
    select.append(o);
  }
  if (selected) select.value = selected;
}

function memberName(id) {
  return state.users.find(u => u.id === id)?.display_name || id;
}

function myRole() {
  return state.members.find(m => m.user_id === state.actor && m.status === 'active')?.role;
}
const admin = () => ['owner', 'admin'].includes(myRole());
const base = () => '/groups/' + state.group.id;
async function refresh() {
  const groups = await all('/groups');
  state.groups = groups;
  const current = state.pendingGroup || state.group?.id || location.pathname.split('/')[3];
  state.pendingGroup = null;
  $('group-list').replaceChildren();
  for (const g of groups) {
    const b = button(g.name + (g.archived_at ? ' · archived' : ''), async () => {
      state.group = g;
      history.pushState(null, '', '/app/groups/' + g.id);
      await refresh();
    });
    if (g.id === current) b.classList.add('selected');
    $('group-list').append(b);
  }
  const g = groups.find(x => x.id === current);
  state.group = g || null;
  $('empty').hidden = !!g;
  $('group-view').hidden = !g;
  if (g) {
    const [detail, members, expenses, settlements, balances] = await Promise.all([api('/groups/' + g.id), all(
      '/groups/' + g.id + '/members'), all('/groups/' + g.id + '/expenses'), all('/groups/' + g.id +
      '/settlements'), all('/groups/' + g.id + '/balances')]);
    state.group = detail;
    state.members = members;
    state.expenses = expenses;
    state.settlements = settlements;
    render(balances);
  }
  state.stale = false;
  $('notice').hidden = true;
}

function render(balances) {
  $('group-name').textContent = state.group.name;
  $('group-state').textContent = `${state.group.archived_at?'ARCHIVED':'ACTIVE'} · ${myRole()} · SGD`;
  $('balances').replaceChildren();
  for (const b of balances) {
    const box = node('div', undefined, 'balance');
    box.append(node('span', b.display_name), node('strong', money(b.balance_minor), BigInt(b.balance_minor) < 0n ?
      'negative' : 'positive'));
    $('balances').append(box);
  }
  const archived = !!state.group.archived_at;
  $('group-tools').replaceChildren();
  if (admin() && !archived) $('group-tools').append(button('Rename', async () => {
    const name = prompt('Group name', state.group.name);
    if (name === null) return;
    await api(base(), 'PATCH', {
      name
    }, state.group.version);
    saved();
  }));
  if (myRole() === 'owner') $('group-tools').append(button(archived ? 'Unarchive' : 'Archive', async () => {
    if (!confirm(`${archived?'Unarchive':'Archive'} this group?`)) return;
    await api(base(), 'PATCH', {
      archived: !archived
    }, state.group.version);
    saved();
  }));
  $('members').replaceChildren();
  for (const m of state.members) {
    const row = node('div', undefined, 'member');
    const info = node('div');
    info.append(node('strong', m.display_name), node('p', `${m.role} · ${m.status}`, 'muted'));
    row.append(info);
    const controls = node('div', undefined, 'controls');
    if (!archived && m.status === 'active') {
      if (myRole() === 'owner' && m.role !== 'owner') {
        controls.append(button(m.role === 'admin' ? 'Make member' : 'Make admin', async () => {
          await api(base() + '/members/' + m.user_id, 'PATCH', {
            role: m.role === 'admin' ? 'member' : 'admin'
          }, m.version);
          saved();
        }));
        controls.append(button('Make owner', async () => {
          if (!confirm('Transfer ownership to ' + m.display_name + '?')) return;
          await api(base() + '/ownership', 'PUT', {
            user_id: m.user_id
          }, state.group.version);
          saved();
        }));
      }
      if (m.role !== 'owner' && (state.actor === m.user_id || myRole() === 'owner' || (myRole() === 'admin' && m
          .role === 'member'))) controls.append(button(m.user_id === state.actor ? 'Leave' : 'Remove', async () => {
        if (!confirm('Remove membership? Balance must be zero.')) return;
        await api(base() + '/members/' + m.user_id, 'DELETE', undefined, m.version);
        saved();
      }, 'danger'));
    }
    row.append(controls);
    $('members').append(row);
  }
  $('add-member').hidden = !admin() || archived;
  const add = $('add-user');
  add.replaceChildren();
  for (const u of state.users.filter(u => !state.members.some(m => m.user_id === u.id && m.status === 'active'))) {
    const o = node('option', u.display_name);
    o.value = u.id;
    add.append(o);
  }
  $('add-member').querySelector('button').disabled = add.options.length === 0;
  $('new-expense').hidden = archived;
  $('new-settlement').hidden = archived;
  renderRecords('expenses', state.expenses, false, archived);
  renderRecords('settlements', state.settlements, true, archived);
}

function renderRecords(target, rows, settlement, archived) {
  $(target).replaceChildren();
  if (!rows.length) $(target).append(node('p', 'Nothing recorded yet.', 'muted'));
  for (const r of rows) {
    const card = node('article', undefined, 'record');
    card.append(node('strong', settlement ? `${memberName(r.from_user_id)} → ${memberName(r.to_user_id)}` : r
      .description), node('p', money(r.amount_minor)), node('p', new Date(r.occurred_at).toLocaleString(), 'muted'));
    if (!settlement) {
      card.append(node('p', 'Paid: ' + r.payers.map(x => `${memberName(x.user_id)} ${money(x.amount_minor)}`).join(
        ', '), 'muted'));
      card.append(node('p', 'Shares: ' + r.shares.map(x => `${memberName(x.user_id)} ${money(x.amount_minor)}`).join(
        ', '), 'muted'));
    }
    if (!archived && (admin() || r.created_by_user_id === state.actor)) {
      const controls = node('div', undefined, 'controls');
      controls.append(button('Edit', () => settlement ? openSettlement(r) : openExpense(r)), button('Delete',
    async () => {
          if (!confirm('Delete this record from balances?')) return;
          await api(base() + '/' + target + '/' + r.id, 'DELETE', undefined, r.version);
          saved();
        }, 'danger'));
      card.append(controls);
    }
    $(target).append(card);
  }
}

function allocationRow(target, item) {
  const row = node('div', undefined, 'allocation');
  const select = node('select');
  select.setAttribute('aria-label', target === 'payer-rows' ? 'Payer' : 'Participant');
  selectUsers(select, item?.user_id);
  const amount = node('input');
  amount.placeholder = 'SGD';
  amount.inputMode = 'decimal';
  amount.setAttribute('aria-label', 'Allocation amount');
  if (item) amount.value = decimal(item.amount_minor);
  row.append(select, amount, button('×', () => row.remove(), 'secondary'));
  $(target).append(row);
  updateSplit();
}

function updateSplit() {
  for (const input of $('share-rows').querySelectorAll('input')) {
    input.classList.toggle('hidden', $('expense-form').elements.mode.value === 'equal');
    input.disabled = $('expense-form').elements.mode.value === 'equal';
  }
}

function openExpense(record) {
  state.editing = record || null;
  const f = $('expense-form');
  f.reset();
  $('expense-title').textContent = record ? 'Edit expense' : 'New expense';
  f.elements.description.value = record?.description || '';
  f.elements.amount.value = record ? decimal(record.amount_minor) : '';
  f.elements.occurred.value = localDate(record?.occurred_at);
  f.elements.mode.value = record ? 'exact' : 'equal';
  $('payer-rows').replaceChildren();
  $('share-rows').replaceChildren();
  for (const x of record?.payers || [{
      user_id: state.actor,
      amount_minor: 0
    }]) allocationRow('payer-rows', x);
  for (const x of record?.shares || state.members.filter(m => m.status === 'active').map(m => ({
      user_id: m.user_id,
      amount_minor: 0
    }))) allocationRow('share-rows', x);
  $('expense-dialog').querySelector('.form-error')?.remove();
  $('expense-dialog').showModal();
}

function openSettlement(record) {
  state.editing = record || null;
  const f = $('settlement-form');
  f.reset();
  $('settlement-title').textContent = record ? 'Edit repayment' : 'Record repayment';
  selectUsers(f.elements.from_user_id, record?.from_user_id || state.actor);
  selectUsers(f.elements.to_user_id, record?.to_user_id || state.members.find(m => m.status === 'active' && m
    .user_id !== state.actor)?.user_id);
  f.elements.amount.value = record ? decimal(record.amount_minor) : '';
  f.elements.occurred.value = localDate(record?.occurred_at);
  $('settlement-dialog').querySelector('.form-error')?.remove();
  $('settlement-dialog').showModal();
}
form('create-group', async d => {
  const g = await api('/groups', 'POST', {
    name: d.get('name')
  });
  state.pendingGroup = g.id;
  $('create-group').reset();
  saved();
});
form('add-member', async d => {
  await api(base() + '/members', 'POST', {
    user_id: d.get('user_id')
  });
  saved();
});
form('expense-form', async d => {
  const data = {
    description: d.get('description'),
    amount_minor: cents(d.get('amount')),
    occurred_at: new Date(d.get('occurred')).toISOString(),
    payers: [...$('payer-rows').children].map(r => ({
      user_id: r.querySelector('select').value,
      amount_minor: cents(r.querySelector('input').value)
    }))
  };
  if (d.get('mode') === 'equal') {
    data.split_mode = 'equal';
    data.participants = [...$('share-rows').children].map(r => r.querySelector('select').value);
  } else data.shares = [...$('share-rows').children].map(r => ({
    user_id: r.querySelector('select').value,
    amount_minor: cents(r.querySelector('input').value)
  }));
  const record = state.editing;
  await api(base() + '/expenses' + (record ? '/' + record.id : ''), record ? 'PATCH' : 'POST', data, record
    ?.version);
  $('expense-dialog').close();
  saved();
});
form('settlement-form', async d => {
  const record = state.editing;
  await api(base() + '/settlements' + (record ? '/' + record.id : ''), record ? 'PATCH' : 'POST', {
    from_user_id: d.get('from_user_id'),
    to_user_id: d.get('to_user_id'),
    amount_minor: cents(d.get('amount')),
    occurred_at: new Date(d.get('occurred')).toISOString()
  }, record?.version);
  $('settlement-dialog').close();
  saved();
});
$('new-expense').onclick = () => openExpense();
$('new-settlement').onclick = () => openSettlement();
$('add-payer').onclick = () => allocationRow('payer-rows');
$('add-share').onclick = () => allocationRow('share-rows');
$('expense-form').elements.mode.onchange = updateSplit;
for (const b of document.querySelectorAll('[data-close]')) b.onclick = () => $(b.dataset.close).close();
$('refresh').onclick = () => run($('refresh'), refresh);
$('actor').onchange = async () => {
  state.actor = $('actor').value;
  localStorage.setItem('firefly.actor', state.actor);
  state.group = null;
  try {
    await refresh();
  } catch (e) {
    notice(e.message, true);
  }
};
window.addEventListener('popstate', () => {
  state.group = null;
  refresh().catch(e => notice(e.message, true));
});
(async () => {
  state.users = await all('/dev/users');
  if (!state.users.some(u => u.id === state.actor)) state.actor = state.users[0]?.id || '';
  selectUsers($('actor'), state.actor, false);
  localStorage.setItem('firefly.actor', state.actor);
  const dashboard = location.pathname !== '/';
  $('landing').hidden = dashboard;
  $('dashboard').hidden = !dashboard;
  if (dashboard) await refresh();
})().catch(e => notice(e.message, true));
