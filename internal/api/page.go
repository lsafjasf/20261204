package api

const statusPageHTML = `<!doctype html>
<html lang="zh-CN">
<head>
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>订阅状态</title>
<style>
  body { font-family: system-ui, sans-serif; margin: 2rem; background: #f7f7f9; color: #1f2430; }
  h1 { font-size: 1.3rem; }
  .grid { display: grid; grid-template-columns: repeat(auto-fit, minmax(220px, 1fr)); gap: .8rem; }
  .card { background: #fff; border: 1px solid #e3e5ea; border-radius: .6rem; padding: 1rem; }
  .card h2 { font-size: .75rem; text-transform: uppercase; color: #6b7280; margin: 0 0 .4rem; }
  .card .v { font-size: 1.15rem; font-weight: 600; word-break: break-all; }
  .badge { display: inline-block; padding: .15rem .55rem; border-radius: 999px; font-size: .85rem; }
  .running, .catching-up { background: #dcfce7; color: #166534; }
  .reconnecting { background: #fef9c3; color: #854d0e; }
  .paused { background: #fee2e2; color: #991b1b; }
  .starting, .stopped { background: #e5e7eb; color: #374151; }
  button { padding: .5rem 1rem; margin: .4rem .4rem .4rem 0; border: 0; border-radius: .5rem; cursor: pointer; font-size: .95rem; }
  .primary { background: #2563eb; color: #fff; }
  .warn { background: #d97706; color: #fff; }
  .danger { background: #dc2626; color: #fff; }
  table { border-collapse: collapse; width: 100%; background: #fff; font-size: .88rem; }
  th, td { border: 1px solid #e3e5ea; padding: .4rem .6rem; text-align: left; }
  th { background: #f3f4f6; }
  pre { background: #111827; color: #e5e7eb; padding: 1rem; border-radius: .6rem; overflow: auto; }
  .muted { color: #6b7280; font-size: .85rem; }
</style>
</head>
<body>
<h1>外部事件订阅状态</h1>
<p>
  <button class="warn" onclick="postAction('/api/pause')">暂停恢复</button>
  <button class="primary" onclick="postAction('/api/resume')">继续恢复</button>
  <button class="danger" onclick="postAction('/api/disconnect')">模拟断线</button>
  <span class="muted">每 1 秒自动刷新 · <a href="/api/status">JSON 接口</a></span>
</p>
<div class="grid" id="cards"></div>
<h2>断线恢复位置</h2>
<div class="card" id="recovery"></div>
<h2>去重留档 (dedup.json)</h2>
<table><thead><tr><th>事件 ID</th><th>序号</th><th>判定</th><th>时间</th></tr></thead>
<tbody id="dedup"></tbody></table>
<h2>不兼容消息 (rejected.json)</h2>
<table><thead><tr><th>事件 ID</th><th>序号</th><th>Schema</th><th>原因</th></tr></thead>
<tbody id="rejected"></tbody></table>
<h2>原始 JSON</h2>
<pre id="raw"></pre>
<script>
function card(title, value) {
  return '<div class="card"><h2>' + title + '</h2><div class="v">' + value + '</div></div>';
}
function postAction(url) {
  fetch(url, { method: 'POST' }).then(refresh);
}
function esc(value) {
  return String(value ?? '').replace(/[&<>"']/g, function (c) {
    return { '&': '&amp;', '<': '&lt;', '>': '&gt;', '"': '&quot;', "'": '&#39;' }[c];
  });
}
function refresh() {
  fetch('/api/status').then(function (r) { return r.json(); }).then(function (s) {
    document.getElementById('cards').innerHTML =
      card('订阅状态', '<span class="badge ' + esc(s.state) + '">' + esc(s.state) + '</span>') +
      card('最后确认序号', esc(s.last_sequence)) +
      card('下一个期望序号', esc(s.next_expected)) +
      card('最后确认事件', esc(s.last_event_id || '-')) +
      card('已处理', esc(s.processed_count)) +
      card('重复去重', esc(s.duplicate_count)) +
      card('乱序缓冲', esc(s.reordered_buffered) + ' (当前 ' + esc(s.buffered_count) + ')') +
      card('不兼容拒识', esc(s.rejected_count)) +
      card('重连次数', esc(s.reconnects)) +
      card('已注册 Schema', esc((s.registered_schemas || []).join(', ') || '-')) +
      card('最后确认时间', esc(s.last_acked_at || '-')) +
      card('最后错误', esc(s.last_error || '-'));
    var rec = s.recovery;
    document.getElementById('recovery').innerHTML = rec ? (
      '<div class="v">' + (rec.in_progress ? '恢复进行中' : '恢复已完成') + '</div>' +
      '<p>恢复起点：序号 <b>' + esc(rec.from_sequence) + '</b>（事件 ' + esc(rec.from_event_id || '-') + '）<br>' +
      '源端高水位：' + esc(rec.watermark) + '<br>开始：' + esc(rec.started_at) +
      (rec.finished_at ? '<br>完成：' + esc(rec.finished_at) : '') + '</p>')
      : '<span class="muted">尚未发生断线恢复（首次连接从游标 0 开始）</span>';
    document.getElementById('dedup').innerHTML = (s.dedup_ledger || []).map(function (d) {
      return '<tr><td>' + esc(d.event_id) + '</td><td>' + esc(d.sequence) +
        '</td><td>' + esc(d.reason) + '</td><td>' + esc(d.observed_at) + '</td></tr>';
    }).join('');
    document.getElementById('rejected').innerHTML = (s.rejected_ledger || []).map(function (r) {
      return '<tr><td>' + esc(r.event.id) + '</td><td>' + esc(r.event.sequence) +
        '</td><td>' + esc(r.event.schema) + '</td><td>' + esc(r.reason) + '</td></tr>';
    }).join('');
    document.getElementById('raw').textContent = JSON.stringify(s, null, 2);
  }).catch(function (err) {
    document.getElementById('raw').textContent = '刷新失败: ' + err;
  });
}
refresh();
setInterval(refresh, 1000);
</script>
</body>
</html>`
