/* MOB, My Own Bots: local web client for the frozen /api contract.
   Every piece of workspace data comes from the server; localStorage only keeps UI disclosure/navigation state. */
(() => {
  'use strict';

  const $ = (selector, root = document) => root.querySelector(selector);
  const esc = (value) => String(value ?? '').replace(/[&<>"']/g, (char) => ({
    '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;'
  }[char]));
  const icon = (name) => `<svg class="i" aria-hidden="true"><use href="#i-${name}"/></svg>`;
  // HTML templates contain only static markup plus esc()-escaped API values.
  // Contextual fragments avoid direct innerHTML sinks while retaining the approved component templates.
  function setHtml(element, html) {
    const range = document.createRange();
    range.selectNodeContents(element);
    element.replaceChildren(range.createContextualFragment(String(html)));
  }
  const reduced = () => window.matchMedia && window.matchMedia('(prefers-reduced-motion: reduce)').matches;
  const slug = (value) => String(value).toLowerCase().replace(/[^a-z0-9]+/g, '-').replace(/^-|-$/g, '');
  const STORAGE_KEY = 'mob-web-ui:v1';

  function readSaved() {
    try {
      const value = JSON.parse(localStorage.getItem(STORAGE_KEY) || '{}');
      return value && typeof value === 'object' ? value : {};
    } catch {
      return {};
    }
  }

  const saved = readSaved();
  const collapsed = new Set(Array.isArray(saved.collapsed) ? saved.collapsed.filter((x) => typeof x === 'string') : []);
  let searchCollapsed = new Set();
  let overviewRequest = 0;
  let lastViewKey = null;
  let lastThread = null;
  let lastBot = null;
  let enterTimer = 0;
  let inkPos = null;
  let lastFocus = null;

  const state = {
    overview: null,
    loading: true,
    loadError: '',
    section: ['bots', 'mensajes', 'global'].includes(saved.section) ? saved.section : 'bots',
    tab: ['resolver', 'chat', 'workers'].includes(saved.tab) ? saved.tab : 'resolver',
    botId: typeof saved.botId === 'string' ? saved.botId : '',
    search: '',
    noGlobal: false,
    botData: null,
    botLoading: false,
    botError: '',
    botRequest: 0,
    threadId: null,
    chatPrefs: Object.create(null),
    chatNotice: Object.create(null),
    chats: new Map(),
    chatPending: new Set(),
    arms: Object.create(null),
    messageDraft: null,
    messagePending: false,
    messageError: ''
  };

  // The family roots are represented by the sidebar sections, not as leaves.
  const FAMILY_ROOTS = new Set(['personales', 'trabajo']);
  const bots = () => (state.overview?.bots || []).filter((bot) => !FAMILY_ROOTS.has(bot.path));
  const botMap = () => new Map(bots().map((bot) => [bot.path, bot]));
  const segs = (id) => String(id).split('/');
  const nameOf = (id) => segs(id).at(-1) || String(id);
  const familyOf = (id) => segs(id)[0];
  const shortOf = (id) => segs(id).slice(-2).join('/');
  const famLabel = (family) => family === 'personales' ? 'Personales' : family === 'trabajo' ? 'Trabajo' : String(family || '');
  const parentOf = (id) => {
    const parent = segs(id).slice(0, -1).join('/');
    return parent && botMap().has(parent) ? parent : null;
  };
  const childrenOf = (id) => bots().filter((bot) => parentOf(bot.path) === id);
  const ancestorsOf = (id) => {
    const result = [];
    let parent = parentOf(id);
    while (parent) {
      result.unshift(parent);
      parent = parentOf(parent);
    }
    return result;
  };

  function persist() {
    try {
      localStorage.setItem(STORAGE_KEY, JSON.stringify({
        section: state.section,
        tab: state.tab,
        botId: state.botId,
        collapsed: [...collapsed]
      }));
    } catch {
      // UI remains usable when storage is disabled.
    }
  }

  async function api(path, options = {}) {
    const request = { ...options, headers: { ...(options.headers || {}) } };
    if (request.body && typeof request.body !== 'string') {
      request.headers['Content-Type'] = 'application/json';
      request.body = JSON.stringify(request.body);
    }
    const response = await fetch(path, request);
    const text = await response.text();
    let data = {};
    if (text) {
      try {
        data = JSON.parse(text);
      } catch {
        throw new Error('El servidor devolvió una respuesta JSON inválida.');
      }
    }
    if (!response.ok) throw new Error(typeof data.error === 'string' ? data.error : `Error HTTP ${response.status}`);
    return data;
  }

  function toast(message) {
    const node = document.createElement('div');
    node.className = 'toast';
    node.setAttribute('role', 'status');
    node.textContent = String(message);
    document.body.appendChild(node);
    setTimeout(() => node.classList.add('out'), 2400);
    setTimeout(() => node.remove(), 2640);
  }

  async function copyText(button) {
    const text = button.dataset.text || '';
    try {
      if (navigator.clipboard?.writeText) {
        await navigator.clipboard.writeText(text);
      } else {
        const area = document.createElement('textarea');
        area.value = text;
        area.style.position = 'fixed';
        area.style.opacity = '0';
        document.body.appendChild(area);
        area.select();
        const copied = document.execCommand && document.execCommand('copy');
        area.remove();
        if (!copied) throw new Error('copy unavailable');
      }
      if (!button.classList.contains('copied')) {
        const html = button.innerHTML;
        button.classList.add('copied');
        setHtml(button, `${icon('check')}Copiado`);
        setTimeout(() => {
          if (!button.isConnected) return;
          button.classList.remove('copied');
          setHtml(button, html);
        }, 1400);
      }
      toast('Copiado al portapapeles');
    } catch {
      toast('No se pudo copiar; seleccioná el texto manualmente');
    }
  }

  const closedSet = () => state.search.trim() ? searchCollapsed : collapsed;
  const isClosed = (key) => closedSet().has(key);

  function reveal(id) {
    collapsed.delete(`sec:${familyOf(id)}`);
    searchCollapsed.delete(`sec:${familyOf(id)}`);
    ancestorsOf(id).forEach((ancestor) => {
      collapsed.delete(`bot:${ancestor}`);
      searchCollapsed.delete(`bot:${ancestor}`);
    });
  }

  function messageThreads(messages = state.overview?.messages || []) {
    const groups = new Map();
    messages.forEach((envelope, index) => {
      const id = String(envelope.trace_id || envelope.id || `sin-id-${index}`);
      if (!groups.has(id)) groups.set(id, { id, messages: [] });
      groups.get(id).messages.push(envelope);
    });
    return [...groups.values()];
  }

  function renderNav() {
    const items = [
      ['bots', 'bot', 'Bots', bots().length],
      ['mensajes', 'net', 'Mensajes entre bots', messageThreads().length],
      ['global', 'globe', 'Alcance global', '']
    ];
    setHtml($('#primary-nav'), items.map(([key, glyph, label, count]) =>
      `<button class="nav-item" data-action="section" data-section="${key}" ${state.section === key ? 'aria-current="page"' : ''} data-od-id="nav-${key}">${icon(glyph)}<span>${label}</span><span class="count">${count}</span></button>`
    ).join(''));
    $('#foot-count').textContent = `${bots().length} bots`;
    $('#foot-root').textContent = state.overview?.root || '';
    const providers = state.overview?.providers || [];
    setHtml($('#foot-providers'), providers.length ? providers.map((provider) => {
      const available = state.overview.providersAvailable?.[provider] !== false;
      return `<span class="provider ${available ? '' : 'unavailable'}" title="${esc(provider)}: ${available ? 'disponible' : 'no disponible'}">${esc(provider)}${available ? '' : ' (no disponible)'}</span>`;
    }).join('<span aria-hidden="true">, </span>') : '<span>Sin proveedores declarados</span>');
  }

  const matches = (id) => !state.search.trim() || String(id).toLowerCase().includes(state.search.trim().toLowerCase());
  const visible = (id) => matches(id) || childrenOf(id).some((child) => visible(child.path));
  const chev = '<svg class="i chev" aria-hidden="true"><use href="#i-chev"/></svg>';

  function treeHtml(ids, groupId) {
    const rows = ids.filter(visible).map((id) => {
      const children = childrenOf(id).map((child) => child.path).filter(visible);
      const current = state.section === 'bots' && state.botId === id;
      const key = `bot:${id}`;
      const closed = children.length > 0 && isClosed(key);
      const group = `grp-${slug(id)}`;
      const holdsActive = closed && state.section === 'bots' && state.botId.startsWith(`${id}/`);
      const twisty = children.length
        ? `<button class="twisty" type="button" data-action="twist" data-key="${esc(key)}" aria-expanded="${!closed}" aria-controls="${esc(group)}" aria-label="${closed ? 'Expandir' : 'Contraer'} ${esc(nameOf(id))}">${chev}</button>`
        : '<span class="twisty-sp" aria-hidden="true"></span>';
      return `<li><div class="tree-row">${twisty}<button class="node ${holdsActive ? 'holds-active' : ''}" data-action="bot" data-bot="${esc(id)}" ${current ? 'aria-current="true"' : ''} aria-label="${esc(id)}${holdsActive ? ', contiene el bot activo' : ''}" title="${esc(id)}">${esc(nameOf(id))}</button></div>${children.length ? treeHtml(children, group).replace('<ul ', `<ul ${closed ? 'hidden ' : ''}`) : ''}</li>`;
    }).join('');
    return rows ? `<ul ${groupId ? `id="${esc(groupId)}" ` : ''}class="tree" role="list">${rows}</ul>` : '';
  }

  function renderTree() {
    const family = (name, after = '') => {
      const all = bots().filter((bot) => familyOf(bot.path) === name);
      const roots = all.filter((bot) => !parentOf(bot.path)).map((bot) => bot.path);
      const key = `sec:${name}`;
      const closed = isClosed(key);
      return `<section class="family" data-od-id="family-${esc(name)}" aria-label="${esc(famLabel(name))}">
        <h2 class="family-head"><button class="family-toggle" type="button" data-action="twist" data-key="${esc(key)}" aria-expanded="${!closed}" aria-controls="sec-${esc(name)}">${chev}<span class="fam-name">${esc(famLabel(name))}</span><span class="count">${all.length}</span></button></h2>
        <div class="family-group" id="sec-${esc(name)}" ${closed ? 'hidden' : ''}>${treeHtml(roots) || `<p class="tree-empty">${state.search ? 'Sin coincidencias' : 'Sin bots'}</p>`}</div>${after}</section>`;
    };
    setHtml($('#tree'), family('personales') + family('trabajo', `<button class="add-row" data-action="new-project" data-od-id="new-project-btn">${icon('plus')}Nuevo proyecto</button>`));
  }

  function toggleDisclosure(button) {
    const key = button.dataset.key;
    const set = closedSet();
    const nowClosed = !set.has(key);
    if (nowClosed) set.add(key); else set.delete(key);
    button.setAttribute('aria-expanded', String(!nowClosed));
    const name = key.startsWith('bot:') ? nameOf(key.slice(4)) : '';
    if (name) button.setAttribute('aria-label', `${nowClosed ? 'Expandir' : 'Contraer'} ${name}`);
    const group = document.getElementById(button.getAttribute('aria-controls'));
    if (group) {
      group.hidden = nowClosed;
      if (!nowClosed && !reduced()) {
        group.classList.remove('opening');
        void group.offsetWidth;
        group.classList.add('opening');
        setTimeout(() => group.classList.remove('opening'), 240);
      }
    }
    const node = button.parentElement?.querySelector('.node');
    if (node && group) node.classList.toggle('holds-active', nowClosed && !!group.querySelector('[aria-current="true"]'));
    persist();
  }

  function renderChrome() {
    const crumb = $('#crumb');
    const tabs = $('#tabs');
    if (state.section === 'bots' && state.botId) {
      const parts = segs(state.botId);
      setHtml(crumb, `<span>${esc(state.overview.root)}</span>${parts.map((part, index) => `<span class="sep">/</span>${index === parts.length - 1 ? `<b>${esc(part)}</b>` : `<span>${esc(part)}</span>`}`).join('')}`);
      const availableTabs = [['resolver', 'Resolver'], ['chat', 'Chat']];
      if (state.botData?.project) availableTabs.push(['workers', 'Workers']);
      if (!availableTabs.some(([key]) => key === state.tab)) state.tab = 'resolver';
      tabs.hidden = false;
      setHtml(tabs, availableTabs.map(([key, label]) => `<button role="tab" class="tab" id="tab-${key}" aria-selected="${state.tab === key}" aria-controls="view" tabindex="${state.tab === key ? 0 : -1}" data-action="tab" data-tab="${key}" data-od-id="tab-${key}">${label}</button>`).join(''));
    } else {
      tabs.hidden = true;
      setHtml(crumb, state.section === 'global'
        ? `<b>${esc(state.overview.globalDir)}</b>`
        : state.section === 'mensajes'
          ? `<span>${esc(state.overview.root)}</span><span class="sep">/</span><b>mensajes</b>`
          : `<b>${esc(state.overview.root)}</b>`);
    }
  }

  function botHead(id, actions = '') {
    const resolution = state.botData?.resolution || {};
    const project = state.botData?.project;
    const location = `${state.overview.root}/${id}`;
    return `<div class="page-head" data-od-id="bot-header"><div>
      <div class="title-row"><h1>${esc(nameOf(id))}</h1><span class="tag">${esc(famLabel(resolution.family || familyOf(id)))}</span><span class="status-word"><span class="dot idle" aria-hidden="true"></span>Inactivo</span>${resolution.provider ? `<span class="tag">${esc(resolution.provider)}</span>` : ''}<span class="tag">${esc(resolution.model || 'modelo por defecto')}</span></div>
      <div class="path">${esc(location)}${project?.repo ? `  ⟶  ${esc(project.repo)}` : ''}</div>
    </div><div class="actions">${actions}</div></div>`;
  }

  function loadingState(label) {
    return `<div class="loading-state" role="status"><img class="loading-icon" src="/static/mob-loading.svg" width="48" height="48" alt=""><span>${esc(label)}</span></div>`;
  }

  function errorState(message, action = 'retry-overview') {
    return `<div class="view-inner"><section class="panel error-state" role="alert"><h1>No se pudo cargar MOB</h1><p>${esc(message)}</p><button class="btn primary" data-action="${action}">Reintentar</button></section></div>`;
  }

  function emptyState(title, detail) {
    return `<div class="empty-state"><h2>${esc(title)}</h2><p>${esc(detail)}</p></div>`;
  }

  function paperSheet(layer, index, total) {
    const source = String(layer.source || 'global');
    const global = source === 'global';
    const own = source === state.botId;
    const label = global ? 'Alcance global' : own ? `Bot ${nameOf(source)}` : `Ancestro ${nameOf(source)}`;
    const file = global ? `${state.overview.globalDir}/index.md` : `${state.overview.root}/${source}/index.md`;
    const content = String(layer.content || '');
    return `<article class="sheet ${index === total - 1 ? 'is-top' : index > 0 ? 'lvl-1' : ''}" style="--i:${Math.min(index, 4)}" aria-label="Capa ${index + 1} de ${total}: ${esc(label)}">
      <span class="folio">${String(index + 1).padStart(2, '0')}<span class="src">${esc(global ? 'global' : own ? 'bot' : 'ancestro')}</span></span>
      <header class="sheet-head"><span class="title">${esc(label)}</span><span class="file">${esc(file)}</span></header>
      <div class="sheet-body">${content.split('\n').map((line) => `<span class="ln">${esc(line)}</span>`).join('')}</div>
    </article>`;
  }

  function codeLine(command, copy = true) {
    return `<div class="code-line"><span class="prompt">$</span><span class="cli-text">${esc(command)}</span>${copy ? `<button class="btn ghost sm copy-inline" type="button" data-action="copy" data-text="${esc(command)}" aria-label="Copiar ${esc(command)}">${icon('copy')}Copiar</button>` : ''}</div>`;
  }

  function skillSource(source) {
    return ({ local: 'bot', inherited: 'ancestros', shared: 'compartidas', global: 'global' })[source] || String(source || 'sin origen');
  }

  function viewResolver() {
    const id = state.botId;
    const { resolution } = state.botData;
    const layers = Array.isArray(resolution.context) ? resolution.context : [];
    const skills = Array.isArray(resolution.skills) ? resolution.skills : [];
    const mcp = Array.isArray(resolution.mcp) ? resolution.mcp : [];
    const allow = Array.isArray(resolution.allow_from) ? resolution.allow_from : [];
    const resolveCommand = `mob resolve ${id} --json${state.noGlobal ? ' --no-global' : ''}`;
    const chatCommand = `mob chat ${id}${resolution.provider ? ` --provider ${resolution.provider}` : ''}`;
    const skillRows = skills.map((skill, index) => `<tr class="skill-row"><td class="folio-n">${String(index + 1).padStart(2, '0')}</td><td><span class="name mono">${esc(skill.name)}</span><span class="why">${esc(skill.owner || '')}</span></td><td><span class="tag ${skill.source === 'local' ? 'strong' : ''}">${esc(skillSource(skill.source))}</span></td><td class="mono skill-path">${esc(skill.path)}</td></tr>`).join('');
    const mcpRows = mcp.map((item) => {
      const command = [item.command, ...(Array.isArray(item.args) ? item.args : [])].filter((part) => part !== undefined && part !== null && part !== '').join(' ');
      const envCount = item.env && typeof item.env === 'object' ? Object.keys(item.env).length : 0;
      return `<li><span class="name">${esc(item.name)}</span><span class="end meta">${envCount ? `${envCount} variables de entorno` : ''}</span><span class="meta mcp-command">${esc(command)}</span></li>`;
    }).join('');
    return `<div class="view-inner">
      ${botHead(id, `<button class="btn primary" data-action="tab" data-tab="chat">${icon('chat')}Abrir chat</button>`)}
      <div class="resolver"><div class="stack">
        <section data-od-id="effective-context" aria-labelledby="h-ctx"><div class="sec-head"><h2 id="h-ctx">Contexto efectivo</h2><span class="meta">capas en orden de resolución</span><span class="right meta">${layers.length} index.md</span></div>
          ${state.noGlobal ? '<p class="note context-note" role="note">Simulación de solo lectura con <code>--no-global</code>: la capa global está excluida. No se modifica ningún mob.toml.</p>' : ''}
          <div class="ledger">${layers.length ? layers.map((layer, index) => paperSheet(layer, index, layers.length)).join('') : emptyState('Sin capas de contexto', 'La resolución no devolvió contenido index.md.')}</div>
        </section>
        <section class="panel" data-od-id="skills" aria-labelledby="h-sk"><div class="panel-head"><h2 id="h-sk">Skills</h2><span class="right meta">${skills.length}</span></div>
          ${skills.length ? `<div class="table-wrap"><table class="t"><thead><tr><th class="folio-n">n.º</th><th>Skill / owner</th><th>Origen</th><th>Ruta</th></tr></thead><tbody>${skillRows}</tbody></table></div>` : emptyState('Sin skills', 'Este bot no resuelve skills locales, heredadas, compartidas ni globales.')}
          <div class="panel-foot">Origen efectivo calculado por MOB: bot, ancestros, compartidas y global</div>
        </section>
      </div><aside class="rail" aria-label="Configuración del bot">
        <section class="rail-sec" data-od-id="inherit-global" aria-labelledby="h-inh"><h2 id="h-inh">Herencia global</h2>
          <div class="inherit-value"><span class="meta">inherit_global</span><code>${resolution.inherit_global ? 'true' : 'false'}</code></div>
          <dl class="kv"><dt>allow_from</dt><dd>${allow.length ? allow.map((item) => `<span class="tag allow-tag">${esc(item)}</span>`).join(' ') : 'Sin entradas'}</dd></dl>
          <label class="check"><input type="checkbox" data-change="noglobal" ${state.noGlobal ? 'checked' : ''} ${state.botLoading ? 'disabled' : ''}>Simular <code>--no-global</code></label>
          <p class="note">Simulación de solo lectura: vuelve a resolver el bot sin escribir en <code>mob.toml</code>.</p>
        </section>
        <section class="rail-sec" data-od-id="mcp" aria-labelledby="h-mcp"><h2 id="h-mcp">MCP<span class="right meta">${mcp.length}</span></h2>
          <ul class="list flush">${mcp.length ? mcpRows : '<li><span class="desc">No hay servidores MCP en la resolución efectiva.</span></li>'}</ul>
        </section>
        <section class="rail-sec" data-od-id="cli-equivalent"><h2>Equivalente en CLI</h2>${codeLine(resolveCommand)}${codeLine(chatCommand)}</section>
      </aside></div></div>`;
  }

  function chatPrefs(id) {
    if (!state.chatPrefs[id]) {
      const providers = state.overview.providers || [];
      const resolved = state.botData?.resolution?.provider || '';
      state.chatPrefs[id] = {
        provider: providers.includes(resolved) ? resolved : providers[0] || resolved,
        model: ''
      };
    }
    return state.chatPrefs[id];
  }

  const conversationKey = (id, prefs = chatPrefs(id), noGlobal = state.noGlobal) => JSON.stringify([id, prefs.provider || '', prefs.model || '', !!noGlobal]);

  function contextSummary() {
    const resolution = state.botData?.resolution || {};
    return `${(resolution.context || []).length} index.md, ${(resolution.skills || []).length} skills, ${(resolution.mcp || []).length} MCP`;
  }

  function chatSource(id) {
    const layers = state.botData?.resolution?.context || [];
    const botLayer = layers.find((layer) => layer.source === id);
    return botLayer ? `${state.overview.root}/${id}/index.md` : '';
  }

  function fmt(text) {
    const lines = esc(text).split('\n');
    let html = '';
    let inList = false;
    lines.forEach((line) => {
      if (line.startsWith('- ')) {
        if (!inList) {
          html += '<ul>';
          inList = true;
        }
        html += `<li>${line.slice(2)}</li>`;
      } else {
        if (inList) {
          html += '</ul>';
          inList = false;
        }
        if (line) html += `<p>${line}</p>`;
      }
    });
    if (inList) html += '</ul>';
    return html.replace(/`([^`]+)`/g, '<code>$1</code>');
  }

  function clockLabel(value) {
    const date = new Date(value);
    if (Number.isNaN(date.getTime())) return String(value || '');
    return date.toLocaleString('es-AR', { day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit' });
  }

  function messagesHtml(id, key) {
    const list = state.chats.get(key) || [];
    const initial = nameOf(id).slice(0, 2).toUpperCase();
    const family = familyOf(id);
    let previousAt = null;
    let previousRole = null;
    const html = list.map((message) => {
      const at = clockLabel(message.at);
      const when = at !== previousAt ? `<div class="when">${esc(at)}</div>` : '';
      const continuous = !when && previousRole === message.role;
      previousAt = at;
      previousRole = message.role;
      const fresh = message.fresh ? 'in' : '';
      message.fresh = false;
      if (message.role === 'user') return `${when}<div class="msg user ${continuous ? 'cont' : ''} ${fresh}"><div class="bubble">${fmt(message.text)}</div></div>`;
      const error = message.role === 'error';
      return `${when}<div class="msg bot ${error ? 'error' : ''} ${continuous ? 'cont' : ''} ${fresh}">${continuous ? '' : `<div class="sender"><span class="av ${esc(family)}" aria-hidden="true">${esc(initial.charAt(0))}</span>${esc(error ? 'Error del proveedor' : nameOf(id))}${message.via ? `<span class="via">${esc(message.via)}</span>` : ''}</div>`}<div class="bubble">${fmt(message.text)}</div>${message.source ? `<div class="src">Fuente: ${esc(message.source)}</div>` : ''}</div>`;
    }).join('');
    const typing = state.chatPending.has(key) ? `<div class="msg bot in"><div class="sender"><span class="av ${esc(family)}" aria-hidden="true">${esc(initial.charAt(0))}</span>${esc(nameOf(id))}</div><div class="typing" role="status"><span class="dots" aria-hidden="true"><i></i><i></i><i></i></span><span>${esc(nameOf(id))} está respondiendo</span></div></div>` : '';
    if (!list.length && !typing) return `<div class="chat-empty"><div class="avatar" aria-hidden="true">${esc(initial)}</div><h2>Conversación con ${esc(nameOf(id))}</h2><p>El contexto ya está compuesto: ${esc(contextSummary())}</p><p>Escribí un mensaje para comenzar. El servidor conserva la sesión de esta combinación de bot, proveedor, modelo y contexto.</p></div>`;
    return html + typing;
  }

  function providerOptions(selected) {
    return (state.overview.providers || []).map((provider) => {
      const available = state.overview.providersAvailable?.[provider] !== false;
      return `<option value="${esc(provider)}" ${provider === selected ? 'selected' : ''} ${available ? '' : 'disabled'}>${esc(provider)}${available ? '' : ' (no disponible)'}</option>`;
    }).join('');
  }

  function chatCommand(id, prefs) {
    return `mob chat ${id}${prefs.provider ? ` --provider ${prefs.provider}` : ''}${prefs.model ? ` --model ${prefs.model}` : ''}${state.noGlobal ? ' --no-global' : ''}`;
  }

  function viewChat() {
    const id = state.botId;
    const prefs = chatPrefs(id);
    const key = conversationKey(id, prefs);
    const unavailable = !!prefs.provider && state.overview.providersAvailable?.[prefs.provider] === false;
    const pending = state.chatPending.has(key);
    const notice = state.chatNotice[id] || '';
    return `<div class="chat" data-od-id="chat"><div class="chat-bar">
      <label class="field-inline">Proveedor<select class="select quiet" data-change="chat-provider" aria-label="Proveedor">${providerOptions(prefs.provider)}</select></label>
      <label class="field-inline">Modelo<input class="input quiet-input chat-model" data-input="chat-model" value="${esc(prefs.model)}" placeholder="por defecto del CLI" aria-label="Modelo; vacío usa el valor por defecto del CLI" autocomplete="off"></label>
      <span class="spacer"></span><button class="ctx-chip" data-action="tab" data-tab="resolver" title="Ver contexto efectivo en Resolver" data-od-id="ctx-chip"><span class="stub">${icon('layers')}contexto</span><span class="body">${esc(contextSummary())}</span></button>
    </div>
    <div class="messages" id="chat-messages" role="log" aria-label="Conversación con ${esc(id)}"><div class="messages-inner">${messagesHtml(id, key)}</div></div>
    <form class="composer" id="composer" data-od-id="composer"><div class="composer-in"><div class="composer-box">
      <label for="chat-input" class="sr-only">Mensaje para ${esc(id)}</label><textarea id="chat-input" rows="2" placeholder="Mensaje para ${esc(nameOf(id))}" ${pending ? 'aria-busy="true"' : ''}></textarea>
      <div class="composer-row"><span class="cmd" id="cmd-preview">${esc(`$ ${chatCommand(id, prefs)}`)}</span><button class="btn primary sm" type="submit" aria-label="Enviar mensaje" ${pending || unavailable ? 'disabled' : ''}>${pending ? 'Enviando…' : 'Enviar'}<kbd aria-hidden="true">⏎</kbd></button></div>
    </div><div class="cli-note"><span id="chat-notice" class="session-notice" role="status">${esc(notice)}</span><span>Se ejecuta con el CLI configurado y tus credenciales locales.${unavailable ? ' El proveedor elegido no está disponible en PATH.' : ''}</span><span class="keys"><kbd>Enter</kbd> envía, <kbd>Shift</kbd><kbd>Enter</kbd> nueva línea</span></div>
    </div></form></div>`;
  }

  function scrollMessages(smooth = false) {
    const node = $('#chat-messages');
    if (!node) return;
    if (smooth && !reduced() && node.scrollTo) node.scrollTo({ top: node.scrollHeight, behavior: 'smooth' });
    else node.scrollTop = node.scrollHeight;
  }

  async function sendChat(text) {
    const id = state.botId;
    const prefs = { ...chatPrefs(id) };
    const noGlobal = state.noGlobal;
    const key = conversationKey(id, prefs, noGlobal);
    const message = String(text || '').trim();
    if (!message || state.chatPending.has(key)) return;
    if (prefs.provider && state.overview.providersAvailable?.[prefs.provider] === false) return;
    const list = state.chats.get(key) || [];
    state.chats.set(key, list);
    list.push({ role: 'user', text: message, at: new Date().toISOString(), fresh: true });
    state.chatPending.add(key);
    const composerInput = $('#chat-input');
    if (composerInput && state.botId === id) composerInput.value = '';
    render();
    scrollMessages(true);
    const source = chatSource(id);
    try {
      const response = await api('/api/chat', {
        method: 'POST',
        body: { bot: id, message, provider: prefs.provider || '', model: prefs.model || '', noGlobal }
      });
      list.push({
        role: 'bot',
        text: String(response.reply || ''),
        at: new Date().toISOString(),
        via: `${prefs.provider || 'proveedor por defecto'}${prefs.model ? `/${prefs.model}` : ''}`,
        source,
        fresh: true
      });
    } catch (error) {
      list.push({ role: 'error', text: error.message, at: new Date().toISOString(), via: prefs.provider, fresh: true });
    } finally {
      state.chatPending.delete(key);
      if (state.section === 'bots' && state.tab === 'chat' && state.botId === id && conversationKey(id) === key) {
        render();
        scrollMessages(true);
        $('#chat-input')?.focus();
      }
    }
  }

  function armState(id) {
    if (!state.arms[id]) state.arms[id] = { worktrees: 1, branch: '', dryRun: true, pending: false, result: null, error: '' };
    return state.arms[id];
  }

  function viewWorkers() {
    const id = state.botId;
    const project = state.botData.project;
    const flow = project.flow || {};
    const workers = Array.isArray(project.workers) ? project.workers : [];
    const gates = flow.gates && typeof flow.gates === 'object' && !Array.isArray(flow.gates) ? Object.entries(flow.gates) : [];
    const worker = flow.worker || workers[0] || '';
    const arm = armState(id);
    const stat = (key, label, value, className = '') => `<div class="stat ${className}" data-od-id="stat-${key}"><div class="k">${esc(label)}</div><div class="v">${esc(value)}</div></div>`;
    const flowJson = JSON.stringify({ repos: { [project.flow_key || '']: flow } }, null, 2);
    const teamRows = [
      `<li><span class="lane on">worker</span><span class="name">${esc(worker || 'sin worker')}</span><span class="desc">Rol 1 · worker de herdr-flow</span></li>`,
      ...gates.map(([role, gate]) => `<li><span class="lane">gate</span><span class="name">${esc(role)}</span><span class="desc">${esc(gate)}</span></li>`)
    ].join('');
    const result = arm.result ? `<section class="panel arm-result" aria-live="polite"><div class="panel-head"><h2>Resultado de herdr-flow</h2></div><div class="panel-body stack-small">
      ${(arm.result.commands || []).length ? `<div class="command-list">${arm.result.commands.map((command) => codeLine(command, false)).join('')}</div>` : ''}
      ${arm.result.output ? `<pre class="output-panel">${esc(arm.result.output)}</pre>` : '<p class="note">El comando no devolvió salida.</p>'}
      ${arm.result.error ? `<p class="inline-error" role="alert">${esc(arm.result.error)}</p>` : ''}
    </div></section>` : '';
    return `<div class="view-inner">${botHead(id, `<button class="btn" data-action="copy" data-text="${esc(project.repo)}">${icon('copy')}Copiar repo</button>`)}
      <div class="project-summary"><span class="tag strong">${esc(project.kind === 'greenfield' ? 'greenfield' : 'existente')}</span><span class="tag">flow: ${esc(project.flow_key)}</span></div>
      <div class="stats" role="group" aria-label="Configuración del proyecto">${stat('workers', 'Workers', workers.length)}${stat('gates', 'Gates', gates.length)}${stat('flow', 'Flow key', project.flow_key, 'key')}${stat('base', 'Rama base', project.base_branch)}</div>
      <div class="project-grid"><section class="panel board" data-od-id="project-team"><div class="board-head"><h2>Equipo herdr-flow</h2><span class="repo">${esc(project.repo)}</span></div><ul class="list">${teamRows}</ul><div class="panel-foot">Solo se muestran los roles presentes en la configuración real del proyecto.</div></section>
      <section class="panel"><div class="panel-head"><h2>Flow entry</h2><span class="right"><button class="btn ghost sm" data-action="copy" data-text="${esc(flowJson)}">${icon('copy')}Copiar JSON</button></span></div><pre class="flow-json">${esc(flowJson)}</pre></section></div>
      <section class="panel arm-panel" data-od-id="arm-panel"><div class="panel-head"><h2>Armar equipo</h2><span class="hint">Ejecuta herdr-flow en esta PC</span></div><form id="arm-form" class="panel-body arm-form" aria-busy="${arm.pending}">
        <div class="form-2"><label class="label">Worktrees<input class="input" type="number" name="worktrees" min="1" max="8" step="1" value="${esc(arm.worktrees)}" data-input="arm-worktrees" required ${arm.pending ? 'disabled' : ''}><span class="help">Entre 1 y 8; es el valor enviado a herdr-flow.</span></label>
        <label class="label">Rama<input class="input mono" name="branch" value="${esc(arm.branch)}" data-input="arm-branch" placeholder="feat/equipo" ${arm.pending ? 'disabled' : ''}><span class="help">Obligatoria cuando worktrees es mayor que 1.</span></label></div>
        <label class="check"><input type="checkbox" name="dryRun" data-change="arm-dry-run" ${arm.dryRun ? 'checked' : ''} ${arm.pending ? 'disabled' : ''}>Dry-run</label>
        <p class="note">“Planear” siempre usa dry-run. “Armar equipo” respeta el checkbox; desmarcalo para ejecutar los cambios reales.</p>
        <p class="inline-error" id="arm-error" role="alert">${esc(arm.error)}</p>
        <div class="row-actions arm-actions"><button class="btn" type="submit" name="intent" value="plan" ${arm.pending ? 'disabled' : ''}>${icon('logs')}Planear (dry-run)</button><button class="btn primary" type="submit" name="intent" value="arm" ${arm.pending ? 'disabled' : ''}>${icon('users')}${arm.pending ? 'Ejecutando…' : 'Armar equipo'}</button></div>
      </form></section>${result}</div>`;
  }

  async function runArm(form, submitter) {
    const id = state.botId;
    const arm = armState(id);
    const data = new FormData(form);
    const worktrees = Number(data.get('worktrees'));
    const branch = String(data.get('branch') || '').trim();
    arm.worktrees = worktrees;
    arm.branch = branch;
    arm.dryRun = data.get('dryRun') === 'on';
    arm.error = '';
    if (!Number.isInteger(worktrees) || worktrees < 1 || worktrees > 8) {
      arm.error = 'Worktrees debe ser un entero entre 1 y 8.';
      render();
      return;
    }
    if (worktrees > 1 && !branch) {
      arm.error = 'Indicá una rama para armar worktrees en paralelo.';
      render();
      return;
    }
    const dryRun = submitter?.value === 'plan' ? true : arm.dryRun;
    arm.pending = true;
    arm.result = null;
    render();
    try {
      arm.result = await api('/api/arm', { method: 'POST', body: { bot: id, worktrees, branch, dryRun } });
    } catch (error) {
      arm.error = error.message;
    } finally {
      arm.pending = false;
      if (state.section === 'bots' && state.tab === 'workers' && state.botId === id) render();
    }
  }

  function payloadText(payload) {
    if (typeof payload === 'string') return payload;
    if (payload === undefined || payload === null) return '';
    try {
      return JSON.stringify(payload, null, 2);
    } catch {
      return String(payload);
    }
  }

  function networkSvg(thread, threads) {
    const personal = bots().filter((bot) => familyOf(bot.path) === 'personales').map((bot) => bot.path);
    const work = bots().filter((bot) => familyOf(bot.path) === 'trabajo').map((bot) => bot.path);
    const width = 760;
    const gutter = 88;
    const laneEnd = (width - gutter) / 2;
    const rightStart = laneEnd + gutter;
    const middle = width / 2;
    const height = Math.max(280, 96 + Math.max(personal.length, work.length, 1) * 42);
    const positions = {};
    [['personales', personal, laneEnd], ['trabajo', work, rightStart]].forEach(([, ids, x]) => {
      ids.forEach((id, index) => {
        positions[id] = { x, y: 64 + (index + 0.5) * ((height - 104) / Math.max(ids.length, 1)) };
      });
    });
    const active = thread ? new Set(thread.messages.flatMap((message) => [message.from, message.to])) : new Set();
    const edges = threads.map((item) => {
      const first = item.messages[0];
      if (!first || !positions[first.from] || !positions[first.to]) return '';
      const a = positions[first.from];
      const b = positions[first.to];
      const current = item.id === thread?.id;
      const cross = familyOf(first.from) !== familyOf(first.to);
      const stroke = current ? 'var(--accent)' : 'var(--line-3)';
      if (!cross) {
        const out = a.x < middle ? 36 : -36;
        return `<path ${current ? 'class="cur" pathLength="1"' : ''} d="M${a.x} ${a.y} C${a.x + out} ${a.y} ${b.x + out} ${b.y} ${b.x} ${b.y}" fill="none" stroke="${stroke}" stroke-width="${current ? 2 : 1.5}"/>`;
      }
      const left = a.x < b.x ? a : b;
      const right = a.x < b.x ? b : a;
      const diamondY = (left.y + right.y) / 2;
      return `<path ${current ? 'class="cur" pathLength="1"' : ''} d="M${left.x} ${left.y} C${middle} ${left.y} ${middle} ${right.y} ${right.x} ${right.y}" fill="none" stroke="${stroke}" stroke-width="${current ? 2 : 1.5}" ${current ? '' : 'stroke-dasharray="4 4"'}/>${current ? `<rect class="cur-mark" x="${middle - 4}" y="${diamondY - 4}" width="8" height="8" transform="rotate(45 ${middle} ${diamondY})" fill="var(--accent)" stroke="var(--accent)" stroke-width="1.5"/>` : ''}`;
    }).join('');
    const nodes = Object.entries(positions).map(([id, position]) => {
      const left = familyOf(id) === 'personales';
      const on = active.has(id);
      return `<circle cx="${position.x}" cy="${position.y}" r="5" fill="${on ? 'var(--accent)' : 'var(--fg-2)'}" stroke="var(--surface)" stroke-width="3"/><text x="${position.x + (left ? -14 : 14)}" y="${position.y + 4}" text-anchor="${left ? 'end' : 'start'}" ${on ? 'style="fill:var(--fg)"' : ''}>${esc(shortOf(id))}</text>`;
    }).join('');
    return `<svg class="network" viewBox="0 0 ${width} ${height}" role="img" aria-label="Red real de bots: Personales y Trabajo separados por la frontera"><rect class="lane-bg" x="1" y="1" width="${laneEnd - 1}" height="${height - 2}" rx="12"/><rect class="lane-bg" x="${rightStart}" y="1" width="${laneEnd - 1}" height="${height - 2}" rx="12"/><line class="border-edge" x1="${laneEnd}" y1="48" x2="${laneEnd}" y2="${height - 16}" stroke-width="2"/><line class="border-edge" x1="${rightStart}" y1="48" x2="${rightStart}" y2="${height - 16}" stroke-width="2"/><text class="lane-label" x="20" y="32">Personales</text><text class="lane-count" x="${laneEnd - 16}" y="32" text-anchor="end">${personal.length} bots</text><text class="lane-label" x="${rightStart + 20}" y="32">Trabajo</text><text class="lane-count" x="${width - 16}" y="32" text-anchor="end">${work.length} bots</text><line x1="${middle}" y1="16" x2="${middle}" y2="${height - 28}" stroke="var(--line-2)" stroke-dasharray="2 6"/><text class="gutter-label" x="${middle}" y="${height - 10}" text-anchor="middle">frontera</text>${edges}${nodes}</svg>`;
  }

  function statusChip(status) {
    const known = ['delivered', 'reply', 'denied', 'failed'].includes(status) ? status : 'delivered';
    const label = { delivered: 'entregado', reply: 'respuesta', denied: 'denegado', failed: 'fallido' }[status] || String(status || 'sin estado');
    return `<span class="status-chip ${known}">${esc(label)}</span>`;
  }

  function defaultMessageDraft(thread) {
    const first = thread?.messages[0];
    const paths = bots().map((bot) => bot.path);
    return {
      from: first?.from || paths[0] || '',
      to: first?.to || paths[1] || paths[0] || '',
      intent: 'ask',
      trace: thread?.id || '',
      message: ''
    };
  }

  function viewMensajes() {
    const threads = messageThreads();
    let thread = threads.find((item) => item.id === state.threadId);
    if (!thread && threads.length) {
      thread = threads.at(-1);
      state.threadId = thread.id;
    }
    const draft = state.messageDraft || (state.messageDraft = defaultMessageDraft(thread));
    const reversed = [...threads].reverse();
    const list = reversed.map((item) => {
      const first = item.messages[0];
      const cross = familyOf(first.from) !== familyOf(first.to);
      return `<li><button class="thread-btn" data-action="thread" data-thread="${esc(item.id)}" ${item.id === thread?.id ? 'aria-current="true"' : ''}><span class="ttl mono">${esc(item.id)}</span><span class="pair">${esc(first.from)} → ${esc(first.to)}</span><span class="thread-excerpt">${esc(payloadText(first.payload).slice(0, 140))}</span><span class="meta">${item.messages.length} ${item.messages.length === 1 ? 'mensaje' : 'mensajes'}</span>${cross ? '<span class="cross">Cruza Personales y Trabajo</span>' : ''}</button></li>`;
    }).join('');
    const initiator = thread?.messages[0]?.from;
    const bubbles = thread ? thread.messages.map((message) => {
      const out = message.from === initiator;
      const cross = familyOf(message.from) !== familyOf(message.to);
      return `${cross ? `<div class="boundary">frontera ${esc(familyOf(message.from))} → ${esc(familyOf(message.to))}</div>` : ''}<article class="msg ${out ? 'out' : 'from'}"><div class="sender"><span class="av ${esc(familyOf(message.from))}" aria-hidden="true">${esc(nameOf(message.from).charAt(0).toUpperCase())}</span>${esc(shortOf(message.from))}<span class="via">${esc(clockLabel(message.time))}</span>${statusChip(message.status)}</div><div class="bubble">${fmt(payloadText(message.payload))}</div><div class="route"><b>${esc(message.from)}</b> → ${esc(message.to)} · ${esc(message.intent || 'ask')}</div>${message.error ? `<p class="inline-error">${esc(message.error)}</p>` : ''}</article>`;
    }).join('') : '';
    const options = (selected) => bots().map((bot) => `<option value="${esc(bot.path)}" ${bot.path === selected ? 'selected' : ''}>${esc(bot.path)}</option>`).join('');
    return `<div class="view-inner"><div class="page-head"><div><h1>Mensajes entre bots</h1><div class="path">Envelopes reales del bus local, agrupados por trace_id</div></div></div><div class="mx">
      <section class="panel" data-od-id="threads" aria-labelledby="h-th"><div class="panel-head"><h2 id="h-th">Hilos</h2><span class="right meta">${threads.length}</span></div>${threads.length ? `<ul class="threads">${list}</ul>` : emptyState('Todavía no hay hilos', 'Enviá el primer mensaje desde el panel de composición.')}</section>
      <div class="stack"><section class="panel" data-od-id="network"><div class="panel-head"><h2>Red</h2><span class="hint">el rombo marca el cruce de frontera del hilo activo</span></div><div class="panel-body">${networkSvg(thread, threads)}</div></section>
      <section class="panel" data-od-id="thread-view" aria-labelledby="h-tv"><div class="panel-head"><h2 id="h-tv" class="mono">${esc(thread?.id || 'Nuevo mensaje')}</h2><span class="right meta">${thread?.messages.length || 0} mensajes</span></div><div class="panel-body"><div class="imsg-list">${bubbles || emptyState('Sin envelopes en este hilo', 'El contenido aparecerá cuando el bus registre mensajes.')}</div></div>
      <form class="panel-foot mx-form" id="mx-form" data-od-id="mx-compose" aria-busy="${state.messagePending}"><div class="mx-compose"><label class="label">De<select class="select" name="from" data-input="mx-from" ${state.messagePending ? 'disabled' : ''}>${options(draft.from)}</select></label><label class="label">Para<select class="select" name="to" data-input="mx-to" ${state.messagePending ? 'disabled' : ''}>${options(draft.to)}</select></label></div>
      <div class="mx-compose"><label class="label">Intent<select class="select" name="intent" data-input="mx-intent" ${state.messagePending ? 'disabled' : ''}>${['ask', 'tell', 'reply'].map((intent) => `<option value="${intent}" ${draft.intent === intent ? 'selected' : ''}>${intent}</option>`).join('')}</select></label><label class="label">Trace <span class="help-inline">(opcional)</span><input class="input mono" name="trace" data-input="mx-trace" value="${esc(draft.trace)}" placeholder="vacío = nuevo trace" ${state.messagePending ? 'disabled' : ''}></label></div>
      <label class="label">Mensaje<textarea class="textarea" name="message" data-input="mx-message" rows="3" placeholder="Mensaje de bot a bot" required ${state.messagePending ? 'disabled' : ''}>${esc(draft.message)}</textarea></label>
      <p class="inline-error" role="alert">${esc(state.messageError)}</p>${state.messagePending ? '<div class="pending-note" role="status"><span class="dots" aria-hidden="true"><i></i><i></i><i></i></span>Enviando y esperando la respuesta del bot receptor…</div>' : ''}
      <div class="compose-actions"><span class="note">El receptor responde mediante su CLI de proveedor configurado; puede demorar.</span><button class="btn primary sm" type="submit" ${state.messagePending || !bots().length ? 'disabled' : ''}>${icon('send')}${state.messagePending ? 'Enviando…' : 'Enviar mensaje'}</button></div></form></section></div></div></div>`;
  }

  async function sendMessage(form) {
    const data = new FormData(form);
    const draft = {
      from: String(data.get('from') || ''),
      to: String(data.get('to') || ''),
      intent: String(data.get('intent') || 'ask'),
      trace: String(data.get('trace') || '').trim(),
      message: String(data.get('message') || '')
    };
    state.messageDraft = draft;
    state.messageError = '';
    if (!draft.message.trim()) {
      state.messageError = 'Escribí un mensaje.';
      render();
      return;
    }
    state.messagePending = true;
    render();
    try {
      const response = await api('/api/messages', {
        method: 'POST',
        body: { from: draft.from, to: draft.to, message: draft.message, intent: draft.intent, trace: draft.trace }
      });
      const envelope = response.envelope || {};
      const traceId = String(envelope.trace_id || envelope.id || draft.trace);
      const remaining = (state.overview.messages || []).filter((message) => String(message.trace_id || message.id) !== traceId);
      state.overview.messages = [...remaining, ...(Array.isArray(response.messages) ? response.messages : [])];
      state.threadId = traceId;
      state.messageDraft = { ...draft, trace: traceId, message: '' };
      state.messageError = envelope.error || '';
    } catch (error) {
      state.messageError = error.message;
    } finally {
      state.messagePending = false;
      if (state.section === 'mensajes') render();
    }
  }

  function skillList(items, emptyLabel) {
    return items.length ? items.map((skill) => `<li><span class="name">${esc(skill.name)}</span><span class="desc mono">${esc(skill.path)}</span><span class="end tag">${esc(skill.source || '')}</span></li>`).join('') : `<li><span class="desc">${esc(emptyLabel)}</span></li>`;
  }

  function viewGlobal() {
    const overview = state.overview;
    const globalSkills = overview.globalSkills || [];
    const sharedSkills = overview.sharedSkills || [];
    const providers = overview.providers || [];
    let number = 0;
    const row = (id, title, subtitle, body) => `<section class="set-row" data-od-id="${id}"><span class="no">${String(++number).padStart(2, '0')}</span><header><h2>${title}</h2><p>${subtitle}</p></header><div class="set-body">${body}</div></section>`;
    const selected = state.botId || '<bot>';
    const globalDocument = overview.globalExists
      ? overview.globalIndex
        ? paperSheet({ source: 'global', content: overview.globalIndex }, 0, 1)
        : emptyState('index.md vacío o ausente', 'El directorio global existe, pero no devolvió contenido para la primera capa.')
      : emptyState('No existe el directorio global', `MOB no encontró ${overview.globalDir}. Los bots resuelven sin esta capa hasta que se cree.`);
    return `<div class="view-inner"><div class="page-head"><div><h1>Alcance global</h1><div class="path">Contexto y skills que heredan los bots con inherit_global = true</div></div></div>
      <div class="ledger-head"><span class="meta">Ruta del alcance global</span><div class="path-copy"><span class="big">${esc(overview.globalDir)}</span><button class="btn sm" data-action="copy" data-text="${esc(overview.globalDir)}">${icon('copy')}Copiar ruta</button></div></div>
      <div class="settings">${row('global-index', 'index.md global', 'Primera capa del contexto efectivo', globalDocument)}
      ${row('global-skills', 'Skills', 'Globales y compartidas, directamente desde overview', `<div class="skill-cols"><div class="panel"><div class="panel-head"><h2>Globales</h2><span class="right meta">${globalSkills.length}</span></div><ul class="list">${skillList(globalSkills, 'No hay skills globales.')}</ul></div><div class="panel"><div class="panel-head"><h2>Compartidas</h2><span class="right meta">${sharedSkills.length}</span></div><ul class="list">${skillList(sharedSkills, 'No hay skills compartidas.')}</ul></div></div>`)}
      ${row('providers', 'Proveedores CLI', 'Disponibilidad real mediante PATH', `<div class="panel"><ul class="list">${providers.length ? providers.map((provider) => { const available = overview.providersAvailable?.[provider] !== false; return `<li><span class="name">${esc(provider)}</span><span class="end provider-state ${available ? 'available' : 'unavailable'}">${available ? 'disponible' : 'no disponible'}</span></li>`; }).join('') : '<li><span class="desc">No hay proveedores declarados.</span></li>'}</ul></div>`)}
      ${row('cli-global', 'Equivalentes en CLI', 'Las mismas operaciones desde la terminal', `<div class="cli-stack">${codeLine(`mob resolve ${selected} --json --no-global`)}${codeLine('mob send <de> <para> "<mensaje>"')}${codeLine('mob log --json')}</div>`)}
      </div></div>`;
  }

  function renderBotView() {
    if (!state.botId) return `<div class="view-inner">${emptyState('No hay bots en este root', 'Creá un proyecto de Trabajo o agregá bots desde la CLI de MOB.')}</div>`;
    if (state.botLoading) return `<div class="view-inner"><div class="page-head"><div><h1>${esc(nameOf(state.botId))}</h1><div class="path">${esc(state.botId)}</div></div></div>${loadingState('Resolviendo el bot…')}</div>`;
    if (state.botError) return errorState(state.botError, 'retry-bot');
    if (!state.botData) return `<div class="view-inner">${loadingState('Esperando la resolución del bot…')}</div>`;
    if (state.tab === 'chat') return viewChat();
    if (state.tab === 'workers' && state.botData.project) return viewWorkers();
    return viewResolver();
  }

  function placeInk() {
    const tabs = $('#tabs');
    if (!tabs || tabs.hidden) {
      inkPos = null;
      return;
    }
    const selected = tabs.querySelector('[aria-selected="true"]');
    if (!selected || !selected.offsetWidth) return;
    const to = `translateX(${selected.offsetLeft + 8}px) scaleX(${(selected.offsetWidth - 16) / 100})`;
    const ink = document.createElement('span');
    ink.className = 'tab-ink';
    ink.setAttribute('aria-hidden', 'true');
    ink.style.transform = inkPos && !reduced() ? inkPos : to;
    tabs.appendChild(ink);
    tabs.classList.add('has-ink');
    if (ink.style.transform !== to) {
      ink.getBoundingClientRect();
      ink.style.transform = to;
    }
    inkPos = to;
  }

  function render(extra) {
    persist();
    if (!state.overview) {
      $('#primary-nav').replaceChildren();
      $('#tree').replaceChildren();
      $('#tabs').hidden = true;
      $('#crumb').textContent = 'MOB';
      $('#foot-count').textContent = '';
      $('#foot-root').textContent = '';
      $('#foot-providers').textContent = '';
      $('#view').classList.remove('is-chat');
      setHtml($('#view'), state.loading ? `<div class="view-inner">${loadingState('Conectando con la API local de MOB…')}</div>` : errorState(state.loadError || 'No hay datos de overview.'));
      return;
    }
    if (state.section === 'bots' && state.botId !== lastBot && botMap().has(state.botId)) reveal(state.botId);
    renderNav();
    renderTree();
    renderChrome();
    const view = $('#view');
    const isChat = state.section === 'bots' && state.tab === 'chat' && !!state.botData;
    view.classList.toggle('is-chat', isChat);
    view.setAttribute('role', state.section === 'bots' ? 'tabpanel' : 'region');
    if (state.section === 'bots') view.setAttribute('aria-labelledby', `tab-${state.tab}`);
    else view.removeAttribute('aria-labelledby');
    setHtml(view, state.section === 'mensajes' ? viewMensajes() : state.section === 'global' ? viewGlobal() : renderBotView());
    const viewKey = `${state.section}|${state.tab}|${state.botId}`;
    const entering = viewKey !== lastViewKey;
    const threadChange = !entering && state.section === 'mensajes' && state.threadId !== lastThread;
    view.classList.remove('enter', 'thread-enter', 'step-global');
    if (entering || threadChange || extra) {
      void view.offsetWidth;
      view.classList.add(entering ? 'enter' : threadChange ? 'thread-enter' : extra);
      clearTimeout(enterTimer);
      enterTimer = setTimeout(() => view.classList.remove('enter', 'thread-enter', 'step-global'), 900);
    }
    const tree = $('#tree');
    if (state.botId !== lastBot && lastBot !== null) {
      tree.classList.add('moved');
      setTimeout(() => tree.classList.remove('moved'), 300);
    }
    lastViewKey = viewKey;
    lastThread = state.threadId;
    lastBot = state.botId;
    placeInk();
    if (isChat) scrollMessages();
  }

  async function loadBot() {
    const id = state.botId;
    if (!id) {
      state.botData = null;
      render();
      return;
    }
    const noGlobal = state.noGlobal;
    const request = ++state.botRequest;
    state.botLoading = true;
    state.botError = '';
    state.botData = null;
    render();
    try {
      const data = await api(`/api/bot?path=${encodeURIComponent(id)}${noGlobal ? '&noGlobal=1' : ''}`);
      if (request !== state.botRequest || id !== state.botId || noGlobal !== state.noGlobal) return;
      state.botData = data;
      chatPrefs(id);
    } catch (error) {
      if (request !== state.botRequest) return;
      state.botError = error.message;
    } finally {
      if (request === state.botRequest) {
        state.botLoading = false;
        render(state.tab === 'resolver' ? 'step-global' : undefined);
      }
    }
  }

  async function loadOverview(options = {}) {
    const request = ++overviewRequest;
    state.loading = true;
    state.loadError = '';
    if (!state.overview) render();
    try {
      const data = await api('/api/overview');
      if (request !== overviewRequest) return;
      state.overview = {
        ...data,
        bots: Array.isArray(data.bots) ? data.bots : [],
        projects: Array.isArray(data.projects) ? data.projects : [],
        messages: Array.isArray(data.messages) ? data.messages : [],
        providers: Array.isArray(data.providers) ? data.providers : [],
        globalSkills: Array.isArray(data.globalSkills) ? data.globalSkills : [],
        sharedSkills: Array.isArray(data.sharedSkills) ? data.sharedSkills : []
      };
      const available = botMap();
      if (options.botId && available.has(options.botId)) state.botId = options.botId;
      else if (!available.has(state.botId)) state.botId = bots()[0]?.path || '';
      if (options.expandTrabajo) collapsed.delete('sec:trabajo');
      state.botData = null;
      state.botError = '';
      state.messageDraft = null;
      state.loading = false;
      render();
      if (state.section === 'bots') await loadBot();
    } catch (error) {
      if (request !== overviewRequest) return;
      state.loading = false;
      state.loadError = error.message;
      state.overview = null;
      render();
    }
  }

  function selectBot(id) {
    if (!botMap().has(id)) return;
    state.section = 'bots';
    state.botId = id;
    state.noGlobal = false;
    state.botRequest++;
    reveal(id);
    $('#app').classList.remove('nav-open');
    loadBot();
    $('#view').focus();
  }

  function openModal(html, onMount) {
    lastFocus = document.activeElement;
    setHtml($('#layer'), `<div class="scrim" data-action="scrim">${html}</div>`);
    const modal = $('#layer [role="dialog"]');
    if (onMount) onMount(modal);
    (modal.querySelector('input:not([type=radio]):not([type=checkbox]), input:checked, select, button.btn') || modal).focus();
  }

  function closeOverlay() {
    const layer = $('#layer');
    const node = layer.firstElementChild;
    const restore = () => {
      if (lastFocus?.focus && lastFocus.isConnected) lastFocus.focus();
    };
    if (!node) {
      layer.replaceChildren();
      restore();
      return;
    }
    if (node.classList.contains('closing')) return;
    if (reduced()) {
      node.remove();
      restore();
      return;
    }
    node.classList.add('closing');
    setTimeout(() => {
      if (node.parentNode) node.remove();
    }, 240);
    restore();
  }

  const modalHead = (id, title) => `<div class="modal-head"><h2 id="${id}">${esc(title)}</h2><button class="icon-btn" type="button" data-action="close" aria-label="Cerrar">${icon('x')}</button></div>`;

  function newProjectModal() {
    const project = { step: 1, kind: 'existing', name: '', repo: '', flowKey: '', baseBranch: '', workers: 'dev,qa,tst', pending: false };
    const botPath = () => `trabajo/${project.name.trim()}`;
    const repoBase = () => project.repo.trim().replace(/[\\/]+$/, '').split(/[\\/]/).at(-1) || '';
    const workerList = () => project.workers.split(',').map((worker) => worker.trim()).filter(Boolean);
    const effectiveBase = () => project.baseBranch.trim() || 'main';
    const effectiveKey = () => project.flowKey.trim() || repoBase();

    function cliPreview() {
      const parts = ['mob project add', botPath() || 'trabajo/', `--${project.kind}`, project.repo.trim() || '<repo>'];
      if (project.flowKey.trim()) parts.push('--key', project.flowKey.trim());
      if (project.baseBranch.trim()) parts.push('--base', project.baseBranch.trim());
      if (project.workers.trim()) parts.push('--workers', workerList().join(','));
      return `$ ${parts.join(' ')}`;
    }

    function structurePreview() {
      const config = [
        '[project]',
        `kind = "${project.kind}"`,
        `repo = "${project.repo.trim() || '<repo>'}"`,
        `flow_key = "${effectiveKey()}"`,
        `base_branch = "${effectiveBase()}"`,
        `workers = [${workerList().map((worker) => `"${worker}"`).join(', ')}]`
      ];
      return `${cliPreview()}\n\n${botPath()}/\n├─ index.md\n├─ mob.toml\n${config.map((line) => `│  ${line}`).join('\n')}\n└─ skills/`;
    }

    function validate(modal, focus = false) {
      let message = '';
      let field = '';
      if (!/^[a-z0-9]+(?:-[a-z0-9]+)*$/.test(project.name.trim())) {
        message = 'La ruta usa minúsculas, números y guiones; por ejemplo: atlas o atlas-be.';
        field = 'name';
      } else if (botMap().has(botPath())) {
        message = `Ya existe ${botPath()}.`;
        field = 'name';
      } else if (!project.repo.trim()) {
        message = 'Indicá la ruta del repositorio.';
        field = 'repo';
      } else if (!workerList().length) {
        message = 'Indicá al menos un worker.';
        field = 'workers';
      }
      const error = $('#np-err', modal);
      error.textContent = message;
      error.classList.toggle('err', !!message);
      modal.querySelectorAll('[data-np-field]').forEach((input) => input.removeAttribute('aria-invalid'));
      if (message && field) {
        const input = modal.querySelector(`[data-np-field="${field}"]`);
        input?.setAttribute('aria-invalid', 'true');
        if (focus) input?.focus();
      }
      return !message;
    }

    function sync(modal, showValidation = true) {
      $('#np-where', modal).textContent = `Se crea en ${state.overview.root}/${botPath()}`;
      $('#np-preview', modal).textContent = structurePreview();
      const keyInput = modal.querySelector('[data-np-field="flowKey"]');
      if (keyInput) keyInput.placeholder = repoBase() || 'flow-key';
      if (showValidation) validate(modal);
    }

    function draw(modal) {
      const body = project.step === 1 ? `<p class="modal-intro">¿El proyecto ya existe o arranca de cero?</p><div class="choice-grid" role="radiogroup" aria-label="Tipo de proyecto"><label class="choice"><input type="radio" name="kind" value="existing" ${project.kind === 'existing' ? 'checked' : ''}><span class="t">Existente</span><span class="d">Importa un repositorio que ya está en esta PC</span></label><label class="choice"><input type="radio" name="kind" value="greenfield" ${project.kind === 'greenfield' ? 'checked' : ''}><span class="t">Greenfield</span><span class="d">Crea la estructura y el repositorio desde cero</span></label></div>` : `
        <label class="label">Ruta del bot<input class="input mono" name="name" data-np-field="name" value="${esc(project.name)}" placeholder="atlas" autocomplete="off" aria-describedby="np-where"><span class="help" id="np-where"></span></label>
        <label class="label">${project.kind === 'existing' ? 'Repositorio a importar' : 'Repositorio a crear'}<input class="input mono" name="repo" data-np-field="repo" value="${esc(project.repo)}" placeholder="~/repos/atlas" autocomplete="off"><span class="help">Ruta local; se permite ~ al comienzo.</span></label>
        <div class="form-2"><label class="label">Flow key <span class="help-inline">(opcional)</span><input class="input mono" name="flowKey" data-np-field="flowKey" value="${esc(project.flowKey)}" placeholder="${esc(repoBase() || 'flow-key')}" autocomplete="off"></label><label class="label">Rama base <span class="help-inline">(opcional)</span><input class="input mono" name="baseBranch" data-np-field="baseBranch" value="${esc(project.baseBranch)}" placeholder="main" autocomplete="off"></label></div>
        <label class="label">Workers<input class="input mono" name="workers" data-np-field="workers" value="${esc(project.workers)}" autocomplete="off"><span class="help">Separados por coma. El primer rol es el worker de herdr-flow; el resto son gates.</span></label>
        <p class="help np-err" id="np-err" role="alert" aria-live="assertive"></p><div class="label">Vista previa real<pre class="tree-preview" id="np-preview"></pre></div>`;
      setHtml(modal, `${modalHead('np-t', 'Nuevo proyecto de Trabajo')}<div class="modal-body">${body}</div><div class="modal-foot"><span class="step">Paso ${project.step} de 2</span>${project.step === 2 ? '<button class="btn ghost" type="button" data-np="back">Atrás</button>' : '<button class="btn ghost" type="button" data-action="close">Cancelar</button>'}<button class="btn primary" type="submit">${project.step === 1 ? 'Continuar' : project.pending ? 'Creando…' : 'Crear proyecto'}</button></div>`);
      if (project.step === 2) sync(modal, false);
    }

    openModal('<form class="modal" role="dialog" aria-modal="true" aria-labelledby="np-t" id="np-form" data-od-id="new-project-modal" novalidate></form>', (modal) => {
      draw(modal);
      modal.addEventListener('change', (event) => {
        if (event.target.name === 'kind') project.kind = event.target.value;
      });
      modal.addEventListener('input', (event) => {
        const field = event.target.dataset.npField;
        if (!field || project.pending) return;
        project[field] = event.target.value;
        sync(modal);
      });
      modal.addEventListener('click', (event) => {
        const button = event.target.closest('[data-np="back"]');
        if (!button || project.pending) return;
        project.step = 1;
        draw(modal);
        modal.querySelector('input:checked')?.focus();
      });
      modal.addEventListener('submit', async (event) => {
        event.preventDefault();
        if (project.pending) return;
        if (project.step === 1) {
          project.step = 2;
          draw(modal);
          modal.querySelector('[data-np-field="name"]')?.focus();
          return;
        }
        if (!validate(modal, true)) return;
        project.pending = true;
        modal.setAttribute('aria-busy', 'true');
        const submit = modal.querySelector('[type="submit"]');
        submit.disabled = true;
        submit.textContent = 'Creando…';
        try {
          const response = await api('/api/projects', {
            method: 'POST',
            body: {
              bot: botPath(),
              kind: project.kind,
              repo: project.repo.trim(),
              flowKey: project.flowKey.trim(),
              baseBranch: project.baseBranch.trim(),
              workers: workerList()
            }
          });
          const created = response.project.bot;
          state.section = 'bots';
          state.tab = 'resolver';
          state.botId = created;
          state.noGlobal = false;
          collapsed.delete('sec:trabajo');
          closeOverlay();
          toast(`Proyecto ${created} creado`);
          await loadOverview({ botId: created, expandTrabajo: true });
        } catch (error) {
          project.pending = false;
          modal.removeAttribute('aria-busy');
          submit.disabled = false;
          submit.textContent = 'Crear proyecto';
          const target = $('#np-err', modal);
          target.textContent = error.message;
          target.classList.add('err');
        }
      });
    });
  }

  const nav = (open) => $('#app').classList.toggle('nav-open', open);

  document.addEventListener('click', (event) => {
    const element = event.target.closest('[data-action]');
    if (!element) return;
    const action = element.dataset.action;
    if (action === 'scrim') {
      if (event.target === element) closeOverlay();
      return;
    }
    switch (action) {
      case 'section':
        state.section = element.dataset.section;
        state.botRequest++;
        nav(false);
        if (state.section === 'bots' && state.botId && !state.botData) loadBot();
        else render();
        $('#view').focus();
        break;
      case 'twist': toggleDisclosure(element); break;
      case 'bot': selectBot(element.dataset.bot); break;
      case 'tab':
        state.tab = element.dataset.tab;
        render();
        if (state.tab === 'chat') $('#chat-input')?.focus();
        break;
      case 'thread': {
        state.threadId = element.dataset.thread;
        state.messageDraft = null;
        state.messageError = '';
        render();
        break;
      }
      case 'open-nav': nav(true); $('#tree-search').focus(); break;
      case 'close-nav': nav(false); break;
      case 'close': closeOverlay(); break;
      case 'new-project': nav(false); newProjectModal(); break;
      case 'copy': copyText(element); break;
      case 'retry-overview': loadOverview(); break;
      case 'retry-bot': loadBot(); break;
    }
  });

  document.addEventListener('change', (event) => {
    const element = event.target;
    const action = element.dataset.change;
    if (action === 'noglobal') {
      const id = state.botId;
      const oldKey = conversationKey(id);
      state.noGlobal = element.checked;
      const nextKey = conversationKey(id);
      if (oldKey !== nextKey) state.chatNotice[id] = 'Cambió el contexto: al abrir Chat se usa otra sesión del servidor.';
      loadBot();
    }
    if (action === 'chat-provider') {
      const id = state.botId;
      const prefs = chatPrefs(id);
      const oldKey = conversationKey(id, prefs);
      prefs.provider = element.value;
      const nextKey = conversationKey(id, prefs);
      if (oldKey !== nextKey) state.chatNotice[id] = 'Nueva combinación de conversación: el servidor usa otra sesión; la anterior se conserva mientras viva el proceso.';
      render();
      $('#chat-input')?.focus();
    }
    if (action === 'arm-dry-run') armState(state.botId).dryRun = element.checked;
  });

  document.addEventListener('input', (event) => {
    const element = event.target;
    if (element.id === 'tree-search') {
      state.search = element.value;
      searchCollapsed = new Set();
      renderTree();
      return;
    }
    const action = element.dataset.input;
    if (action === 'chat-model') {
      const id = state.botId;
      const prefs = chatPrefs(id);
      const oldKey = conversationKey(id, prefs);
      prefs.model = element.value;
      const key = conversationKey(id, prefs);
      if (oldKey !== key) state.chatNotice[id] = 'Cambió el modelo: esta conversación usa otra sesión del servidor.';
      const preview = $('#cmd-preview');
      if (preview) preview.textContent = `$ ${chatCommand(id, prefs)}`;
      const notice = $('#chat-notice');
      if (notice) notice.textContent = state.chatNotice[id] || '';
      const container = $('#chat-messages .messages-inner');
      if (container) setHtml(container, messagesHtml(id, key));
      scrollMessages();
    }
    if (action === 'arm-worktrees') armState(state.botId).worktrees = element.value;
    if (action === 'arm-branch') armState(state.botId).branch = element.value;
    if (action?.startsWith('mx-') && state.messageDraft) {
      const field = action.slice(3);
      state.messageDraft[field] = element.value;
      state.messageError = '';
      const error = $('#mx-form .inline-error');
      if (error) error.textContent = '';
    }
  });

  document.addEventListener('submit', (event) => {
    if (event.target.id === 'composer') {
      event.preventDefault();
      const textarea = $('#chat-input');
      sendChat(textarea.value);
      setTimeout(() => $('#chat-input')?.focus(), 0);
    }
    if (event.target.id === 'mx-form') {
      event.preventDefault();
      sendMessage(event.target);
    }
    if (event.target.id === 'arm-form') {
      event.preventDefault();
      runArm(event.target, event.submitter);
    }
  });

  document.addEventListener('keydown', (event) => {
    if (event.key === 'Escape') {
      const overlay = $('#layer').firstElementChild;
      if (overlay && !overlay.classList.contains('closing')) closeOverlay();
      else nav(false);
      return;
    }
    if (event.key === '/' && !/INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName)) {
      event.preventDefault();
      nav(true);
      $('#tree-search').focus();
      return;
    }
    if (event.target.id === 'chat-input' && event.key === 'Enter' && !event.shiftKey) {
      event.preventDefault();
      $('#composer').requestSubmit();
      return;
    }
    if (event.target.getAttribute('role') === 'tab' && (event.key === 'ArrowRight' || event.key === 'ArrowLeft')) {
      const tabs = [...document.querySelectorAll('[role="tab"]')];
      const index = tabs.indexOf(event.target);
      const next = tabs[(index + (event.key === 'ArrowRight' ? 1 : -1) + tabs.length) % tabs.length];
      state.tab = next.dataset.tab;
      render();
      $(`#tab-${state.tab}`)?.focus();
    }
    if (event.key === 'Tab') {
      const dialog = $('#layer > :not(.closing) [role="dialog"], #layer > [role="dialog"]:not(.closing)');
      if (!dialog) return;
      const focusable = [...dialog.querySelectorAll('button, input, select, textarea, [tabindex]:not([tabindex="-1"])')].filter((node) => !node.disabled);
      if (!focusable.length) return;
      if (event.shiftKey && document.activeElement === focusable[0]) {
        event.preventDefault();
        focusable.at(-1).focus();
      } else if (!event.shiftKey && document.activeElement === focusable.at(-1)) {
        event.preventDefault();
        focusable[0].focus();
      }
    }
  });

  loadOverview();
})();
