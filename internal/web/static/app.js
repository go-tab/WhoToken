(function () {
  'use strict';

  var $ = function (id) { return document.getElementById(id); };
  var serviceToken = $('service-token');
  var portalSelect = $('portal');
  var tokenInput = $('token');
  var resultEl = $('result');
  var rawEl = $('raw');
  var statusEl = $('conn-status');
  var portals = [];

  function headers() {
    var h = { 'Content-Type': 'application/json' };
    if (serviceToken.value.trim()) h.Authorization = 'Bearer ' + serviceToken.value.trim();
    return h;
  }

  async function api(path, options) {
    var res = await fetch(path, Object.assign({ headers: headers() }, options || {}));
    var payload = await res.json();
    if (!res.ok) throw new Error(payload.message || ('HTTP ' + res.status));
    return payload.data;
  }

  function showWiring() {
    var p = portals.find(function (item) { return item.name === portalSelect.value; });
    var values = p
      ? [p.base_url, p.introspect_path || '（插件默认）', p.third_type || '（默认）', p.tenant_id || '（默认）']
      : ['—', '—', '—', '—'];
    var nodes = $('wiring').querySelectorAll('dd');
    values.forEach(function (value, i) { if (nodes[i]) nodes[i].textContent = value; });
  }

  async function loadPortals() {
    statusEl.textContent = '载入中…';
    try {
      var data = await api('/v1/portals');
      portals = Array.isArray(data.portals) ? data.portals : [];
      portalSelect.innerHTML = '';
      portals.forEach(function (p) {
        var opt = document.createElement('option');
        opt.value = p.name;
        opt.textContent = p.name + '（' + p.kind + '）';
        portalSelect.appendChild(opt);
      });
      statusEl.textContent = portals.length ? '已载入 ' + portals.length + ' 个门户' : '没有启用的门户';
      showWiring();
    } catch (err) {
      statusEl.textContent = '载入失败：' + err.message;
    }
  }

  async function introspect() {
    var token = tokenInput.value.trim();
    var portal = portalSelect.value;
    if (!portal) { resultEl.textContent = '请先载入门户并选择一项。'; return; }
    if (!token) { resultEl.textContent = '请填写门户令牌。'; return; }
    resultEl.textContent = '请求中…';
    rawEl.hidden = true;
    try {
      var data = await api('/v1/introspect', {
        method: 'POST',
        body: JSON.stringify({ portal: portal, jeecgtoken: token })
      });
      var badge = document.createElement('span');
      badge.className = 'badge ' + (data.valid ? 'ok' : 'bad');
      badge.textContent = data.valid ? '令牌有效' : '令牌无效';
      resultEl.textContent = '';
      resultEl.appendChild(badge);
      resultEl.appendChild(document.createTextNode(
        data.valid
          ? [data.username, data.realname].filter(Boolean).join(' / ') || '（无用户名）'
          : (data.reason || '门户判定无效')
      ));
      var details = document.createElement('div');
      details.textContent = data.valid
        ? ['组织编码：' + (data.org_code || '—'), '组织名称：' + (data.org_name || '—'),
           '部门：' + (data.depart_ids || '—'), '角色：' + ((data.roles || []).join('、') || '—')].join('　')
        : '';
      resultEl.appendChild(details);
      rawEl.textContent = JSON.stringify(data, null, 2);
      rawEl.hidden = false;
    } catch (err) {
      resultEl.textContent = '解析失败：' + err.message;
    }
  }

  $('load-portals').addEventListener('click', loadPortals);
  $('introspect').addEventListener('click', introspect);
  $('clear').addEventListener('click', function () { tokenInput.value = ''; resultEl.textContent = '已清空令牌。'; rawEl.hidden = true; });
  portalSelect.addEventListener('change', showWiring);
  serviceToken.addEventListener('keydown', function (e) { if (e.key === 'Enter') loadPortals(); });

  var fromUrl = new URLSearchParams(window.location.search).get('jeecgtoken');
  if (fromUrl) {
    tokenInput.value = fromUrl;
    var url = new URL(window.location.href);
    url.searchParams.delete('jeecgtoken');
    window.history.replaceState(null, '', url.pathname + url.search + url.hash);
  }
})();
