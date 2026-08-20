const API = '/api/v1';

async function api(path, opts = {}) {
  const res = await fetch(path, opts);
  const contentType = res.headers.get('content-type') || '';
  let body = null;
  if (contentType.includes('json')) body = await res.json();
  if (!res.ok) {
    const err = new Error(body?.error?.message || res.statusText);
    err.code = body?.error?.code;
    err.status = res.status;
    throw err;
  }
  return body;
}

function esc(s) {
  if (s === null || s === undefined) return '';
  return String(s).replace(/[&<>"']/g, c => ({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;',"'":'&#39;'}[c]));
}

function showError(msg) {
  const el = document.getElementById('error');
  el.textContent = msg;
  el.style.display = 'block';
}
function showSuccess(msg) {
  const el = document.getElementById('success');
  el.textContent = msg;
  el.style.display = 'block';
}
function clearMsgs() {
  document.getElementById('error').style.display = 'none';
  document.getElementById('success').style.display = 'none';
}

function table(headers, rows) {
  if (!rows.length) return '<p>暂无数据</p>';
  let html = '<table><thead><tr>' + headers.map(h => `<th>${esc(h)}</th>`).join('') + '</tr></thead><tbody>';
  for (const r of rows) {
    html += '<tr>' + r.map(c => `<td>${esc(c)}</td>`).join('') + '</tr>';
  }
  return html + '</tbody></table>';
}

// ---------- Dashboard ----------
function pageDashboard() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>服务状态</h2><p id="healthinfo">加载中…</p></div>
    <div class="card"><h2>解析记录（最近）</h2><div id="recs">加载中…</div></div>
  `;
  fetch('/healthz').then(r => r.json()).then(d => {
    document.getElementById('healthinfo').textContent = `status=${d.status}, time=${d.time}`;
  }).catch(() => document.getElementById('healthinfo').textContent = '健康检查失败');
  api(`${API}/records?limit=10`).then(p => {
    document.getElementById('recs').innerHTML = table(['设备号','测点','类型','值','序列号','topic','时间'],
      p.items.map(r => [r.device_no, r.point_code, r.point_type, r.value, r.frame_seq, r.route_topic, r.ingested_at]));
  }).catch(e => showError(e.message));
}

// ---------- Devices ----------
function pageDevices() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>注册设备</h2>
      <form id="devform">
        <label>设备号<input name="device_no" placeholder="DEV00000001" required></label>
        <label>名称<input name="name" required></label>
        <label>工厂<input name="plant"></label>
        <button class="action" type="submit">创建</button>
      </form>
    </div>
    <div class="card"><h2>设备列表</h2><div id="list"></div></div>
  `;
  document.getElementById('devform').addEventListener('submit', async (e) => {
    e.preventDefault(); clearMsgs();
    const fd = new FormData(e.target);
    try {
      await api(`${API}/devices`, { method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify(Object.fromEntries(fd)) });
      showSuccess('设备已创建'); loadDevices();
    } catch (err) { showError(err.message); }
  });
  async function loadDevices() {
    try {
      const p = await api(`${API}/devices`);
      document.getElementById('list').innerHTML = table(['ID','设备号','名称','工厂','状态','版本'],
        p.items.map(d => [d.id, d.device_no, d.name, d.plant, d.status, d.version]));
    } catch (e) { showError(e.message); }
  }
  loadDevices();
}

// ---------- Points ----------
function pagePoints() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>新建测点映射</h2>
      <form id="ptform">
        <label>设备号<input name="device_no" required></label>
        <label>测点编码<input name="point_code" required></label>
        <label>测点类型<input name="point_type" required></label>
        <label>单位<input name="unit"></label>
        <button class="action" type="submit">创建</button>
      </form>
    </div>
    <div class="card"><h2>测点列表</h2><div id="list"></div></div>
  `;
  document.getElementById('ptform').addEventListener('submit', async (e) => {
    e.preventDefault(); clearMsgs();
    const fd = new FormData(e.target);
    try {
      await api(`${API}/points`, { method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify(Object.fromEntries(fd)) });
      showSuccess('测点已创建'); loadPoints();
    } catch (err) { showError(err.message); }
  });
  async function loadPoints() {
    try {
      const p = await api(`${API}/points?limit=100`);
      document.getElementById('list').innerHTML = table(['设备号','测点编码','类型','单位','状态'],
        p.items.map(x => [x.device_no, x.point_code, x.point_type, x.unit, x.status]));
    } catch (e) { showError(e.message); }
  }
  loadPoints();
}

// ---------- Routes ----------
function pageRoutes() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>新建路由</h2>
      <form id="rtform">
        <label>名称<input name="name" required></label>
        <label>topic<input name="topic" required></label>
        <label>匹配类型<select name="match_type"><option value="device">device</option><option value="point_type">point_type</option></select></label>
        <label>匹配值<input name="match_value" required></label>
        <label>目标<input name="target"></label>
        <button class="action" type="submit">创建</button>
      </form>
    </div>
    <div class="card"><h2>路由列表</h2><div id="list"></div></div>
  `;
  document.getElementById('rtform').addEventListener('submit', async (e) => {
    e.preventDefault(); clearMsgs();
    const fd = new FormData(e.target);
    try {
      await api(`${API}/routes`, { method: 'POST', headers: {'Content-Type':'application/json'}, body: JSON.stringify(Object.fromEntries(fd)) });
      showSuccess('路由已创建'); loadRoutes();
    } catch (err) { showError(err.message); }
  });
  async function loadRoutes() {
    try {
      const p = await api(`${API}/routes?limit=100`);
      document.getElementById('list').innerHTML = table(['ID','名称','topic','匹配类型','匹配值','状态'],
        p.items.map(x => [x.id, x.name, x.topic, x.match_type, x.match_value, x.status]));
    } catch (e) { showError(e.message); }
  }
  loadRoutes();
}

// ---------- Records ----------
function pageRecords() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>记录查询</h2>
      <form id="recform">
        <label>设备号<input name="device_no"></label>
        <label>测点编码<input name="point_code"></label>
        <button class="action" type="submit">查询</button>
      </form>
    </div>
    <div class="card"><div id="list"></div></div>
  `;
  async function load(qs = '') {
    try {
      const p = await api(`${API}/records?limit=50${qs}`);
      document.getElementById('list').innerHTML = table(['设备号','测点','类型','值','单位','序列号','topic','时间'],
        p.items.map(r => [r.device_no, r.point_code, r.point_type, r.value, r.unit, r.frame_seq, r.route_topic, r.ingested_at]));
    } catch (e) { showError(e.message); }
  }
  document.getElementById('recform').addEventListener('submit', (e) => {
    e.preventDefault(); const fd = new FormData(e.target);
    const qs = new URLSearchParams(); if (fd.get('device_no')) qs.set('device_no', fd.get('device_no'));
    if (fd.get('point_code')) qs.set('point_code', fd.get('point_code'));
    load('&' + qs.toString());
  });
  load();
}

// ---------- Drop logs ----------
function pageDrops() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>丢弃日志</h2><div id="list"></div></div>
  `;
  api(`${API}/drop-logs?limit=100`).then(p => {
    document.getElementById('list').innerHTML = table(['ID','设备号','序列号','原因','raw摘要','时间'],
      p.items.map(d => [d.id, d.device_no || '', d.frame_seq || '', d.reason, d.raw_hex, d.dropped_at]));
  }).catch(e => showError(e.message));
}

// ---------- History ----------
function pageHistory() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>变更历史</h2><div id="list"></div></div>
  `;
  api(`${API}/change-history?limit=100`).then(p => {
    document.getElementById('list').innerHTML = table(['ID','实体类型','实体键','操作','时间'],
      p.items.map(h => [h.id, h.entity_type, h.entity_key, h.operation, h.changed_at]));
  }).catch(e => showError(e.message));
}

// ---------- Debug frame upload ----------
function pageDebug() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>帧上报调试</h2>
      <p class="mono">输入完整十六进制帧（47 字节 = 94 个 hex 字符），例如合法帧可通过下方生成。</p>
      <textarea id="hex"></textarea><br><br>
      <button class="action" id="send">发送帧</button>
      <button class="action" id="gen">生成合法示例帧</button>
    </div>
    <div class="card"><div id="result"></div></div>
  `;

  // simple CRC16-MODBUS used to build a sample frame
  function crc16(bytes) {
    let crc = 0xFFFF;
    for (const b of bytes) {
      crc ^= b;
      for (let i = 0; i < 8; i++) crc = (crc & 1) ? (crc >> 1) ^ 0xA001 : crc >> 1;
    }
    return crc & 0xFFFF;
  }
  function buildSampleFrame() {
    const buf = new Uint8Array(47);
    buf[0] = 0xA5; buf[1] = 0x5A; buf[2] = 0x01;
    buf[3] = 0; buf[4] = 40;
    const dev = 'DEV00000001';
    for (let i = 0; i < 12; i++) buf[5+i] = dev.charCodeAt(i);
    buf[17]=0; buf[18]=0; buf[19]=0; buf[20]=1; // seq 1
    const ts = BigInt(Date.now());
    for (let i = 0; i < 8; i++) buf[21+i] = Number((ts >> BigInt(8*(7-i))) & 0xFFn);
    const code = 'TEMP0001';
    for (let i = 0; i < 8; i++) buf[29+i] = code.charCodeAt(i);
    // value 23.5 as float64
    const dv = new DataView(buf.buffer); dv.setFloat64(37, 23.5, false);
    const crc = crc16(buf.slice(2, 45));
    buf[45] = crc & 0xFF; buf[46] = (crc >> 8) & 0xFF;
    return buf;
  }

  document.getElementById('gen').addEventListener('click', () => {
    const f = buildSampleFrame();
    let hex = '';
    for (const b of f) hex += b.toString(16).padStart(2, '0');
    document.getElementById('hex').value = hex;
  });

  document.getElementById('send').addEventListener('click', async () => {
    clearMsgs();
    const hex = document.getElementById('hex').value.trim().replace(/\s/g, '');
    if (hex.length % 2 !== 0) { showError('hex 长度必须为偶数'); return; }
    const bytes = new Uint8Array(hex.length / 2);
    for (let i = 0; i < bytes.length; i++) bytes[i] = parseInt(hex.substr(i*2, 2), 16);
    try {
      const res = await fetch(`${API}/frames`, { method: 'POST', body: bytes });
      const body = await res.json().catch(() => null);
      if (res.ok) {
        document.getElementById('result').innerHTML = `<pre class="mono">${JSON.stringify(body, null, 2)}</pre>`;
        showSuccess('上报成功');
      } else {
        document.getElementById('result').innerHTML = `<pre class="mono">${JSON.stringify(body, null, 2)}</pre>`;
        showError(body?.error?.message || res.statusText);
      }
    } catch (e) { showError(e.message); }
  });
}

// ---------- Stats ----------
function pageStats() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>统计概览</h2><div id="summary">加载中…</div></div>
    <div class="card"><h2>设备统计</h2><div id="devstats">加载中…</div></div>
  `;
  api(`${API}/stats`).then(s => {
    document.getElementById('summary').innerHTML = table(
      ['总上报','总丢弃','丢弃率','活跃设备','在线设备','活跃告警','待投递','每分钟吞吐'],
      [[s.total_reports, s.total_drops, (s.drop_rate*100).toFixed(2)+'%', s.active_devices, s.online_devices, s.active_alerts, s.pending_outbox, s.throughput_per_min]]
    );
  }).catch(e => showError(e.message));
  api(`${API}/stats/devices?limit=100`).then(p => {
    document.getElementById('devstats').innerHTML = table(['设备号','上报量','丢弃量','在线状态','最后上报'],
      p.items.map(d => [d.device_no, d.report_count, d.drop_count, d.online_status, d.last_seen_at || '']));
  }).catch(e => showError(e.message));
}

// ---------- Alerts ----------
function pageAlerts() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>告警列表</h2><div id="list">加载中…</div></div>
  `;
  async function load() {
    try {
      const p = await api(`${API}/alerts?limit=100`);
      document.getElementById('list').innerHTML = table(['ID','设备号','测点','类型','阈值','值','状态','时间'],
        p.items.map(a => [a.id, a.device_no, a.point_code, a.alert_type, a.threshold, a.value, a.status, a.triggered_at]));
    } catch (e) { showError(e.message); }
  }
  load();
}

// ---------- Outbox ----------
function pageOutbox() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>下行投递队列</h2><div id="list">加载中…</div></div>
  `;
  api(`${API}/outbox?limit=100`).then(p => {
    document.getElementById('list').innerHTML = table(['ID','事件类型','topic','状态','尝试次数','最后错误'],
      p.items.map(e => [e.id, e.event_type, e.topic, e.status, e.attempts, e.last_error]));
  }).catch(e => showError(e.message));
}

// ---------- Import ----------
function pageImport() {
  const el = document.getElementById('content');
  el.innerHTML = `
    <div class="card"><div id="error" class="errorbox"></div><div id="success" class="successbox"></div></div>
    <div class="card"><h2>设备 CSV 导入</h2>
      <p class="mono">格式：device_no,name,plant（每行一个）</p>
      <form id="devimport"><textarea name="csv"></textarea><br><br>
      <button class="action" type="submit">导入设备</button></form>
    </div>
    <div class="card"><h2>测点 CSV 导入</h2>
      <p class="mono">格式：device_no,point_code,point_type,unit,alarm_high,alarm_low</p>
      <form id="ptimport"><textarea name="csv"></textarea><br><br>
      <button class="action" type="submit">导入测点</button></form>
    </div>
    <div class="card"><div id="result"></div></div>
  `;
  document.getElementById('devimport').addEventListener('submit', async (e) => {
    e.preventDefault(); clearMsgs();
    const csv = new FormData(e.target).get('csv');
    try {
      const res = await api(`${API}/importer/devices`, { method:'POST', headers:{'Content-Type':'text/csv'}, body: csv });
      document.getElementById('result').innerHTML = `<pre class="mono">${JSON.stringify(res, null, 2)}</pre>`;
      showSuccess('导入完成');
    } catch (err) { showError(err.message); }
  });
  document.getElementById('ptimport').addEventListener('submit', async (e) => {
    e.preventDefault(); clearMsgs();
    const csv = new FormData(e.target).get('csv');
    try {
      const res = await api(`${API}/importer/points`, { method:'POST', headers:{'Content-Type':'text/csv'}, body: csv });
      document.getElementById('result').innerHTML = `<pre class="mono">${JSON.stringify(res, null, 2)}</pre>`;
      showSuccess('导入完成');
    } catch (err) { showError(err.message); }
  });
}

// ---------- Router ----------
const pages = { dashboard: pageDashboard, devices: pageDevices, points: pagePoints, routes: pageRoutes, records: pageRecords, drops: pageDrops, history: pageHistory, stats: pageStats, alerts: pageAlerts, outbox: pageOutbox, import: pageImport, debug: pageDebug };

document.querySelectorAll('nav button').forEach(btn => {
  btn.addEventListener('click', () => {
    document.querySelectorAll('nav button').forEach(b => b.classList.remove('active'));
    btn.classList.add('active');
    pages[btn.dataset.page]();
  });
});

// health check on load
fetch('/healthz').then(r => r.json()).then(d => {
  const el = document.getElementById('health');
  el.textContent = 'healthy';
  el.className = 'health ok';
}).catch(() => {
  const el = document.getElementById('health');
  el.textContent = 'down';
  el.className = 'health err';
});

pageDashboard();
