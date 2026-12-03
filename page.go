package main

import "net/http"

const statusPage = `<!doctype html>
<html lang="zh">
<head>
<meta charset="utf-8">
<title>等待者状态</title>
<style>
body{font-family:system-ui,sans-serif;margin:2rem;max-width:60rem}
table{border-collapse:collapse;width:100%;margin-bottom:2rem}
th,td{border:1px solid #ccc;padding:.4rem .6rem;text-align:left;font-size:.9rem}
th{background:#f3f3f3}
.src{color:#0a7d2c;font-weight:600}
</style>
</head>
<body>
<h1>请求合并状态</h1>
<h2>在途等待者</h2>
<table id="inflight"><thead><tr>
<th>提示词</th><th>权限</th><th>模型版本</th><th>合并来源</th><th>等待者</th>
</tr></thead><tbody></tbody></table>
<h2>历史（含参与者取消）</h2>
<table id="history"><thead><tr>
<th>提示词</th><th>权限</th><th>模型版本</th><th>合并来源</th><th>参与者状态</th><th>结果</th>
</tr></thead><tbody></tbody></table>
<script>
async function refresh(){
  const st = await (await fetch('/status')).json();
  const hi = await (await fetch('/history')).json();
  document.querySelector('#inflight tbody').innerHTML = (st.in_flight||[]).map(g =>
    '<tr><td>'+esc(g.key.prompt)+'</td><td>'+esc(g.key.permissions)+'</td><td>'+esc(g.key.model_version)+
    '</td><td class="src">'+esc(g.merge_source)+'</td><td>'+
    g.waiters.map(w=>esc(w.id)+' ('+w.state+')').join(', ')+'</td></tr>').join('');
  document.querySelector('#history tbody').innerHTML = (hi.requests||[]).map(r =>
    '<tr><td>'+esc(r.key.prompt)+'</td><td>'+esc(r.key.permissions)+'</td><td>'+esc(r.key.model_version)+
    '</td><td class="src">'+esc(r.merge_source)+'</td><td>'+
    r.participants.map(p=>esc(p.id)+' ('+p.state+')').join(', ')+'</td><td>'+esc(r.result||'')+'</td></tr>').join('');
}
function esc(s){return String(s).replace(/[&<>"]/g,c=>({'&':'&amp;','<':'&lt;','>':'&gt;','"':'&quot;'}[c]))}
refresh(); setInterval(refresh, 1000);
</script>
</body>
</html>`

func (s *server) handleStatusPage(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	_, _ = w.Write([]byte(statusPage))
}
