package main

import (
	"log"
	"net/http"
	"strings"
)

func main() {
	st, err := openStore("data/traces.json")
	if err != nil {
		log.Fatalf("open store: %v", err)
	}
	srv := &server{st: st, rn: &runner{}}

	mux := http.NewServeMux()
	mux.HandleFunc("GET /", srv.handleIndex)
	mux.HandleFunc("POST /batches", srv.handleRunBatch)
	mux.HandleFunc("GET /batches/{batchID}", srv.handleBatch)
	mux.HandleFunc("GET /batches/{batchID}/traces/{traceID}", srv.handleTrace)

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}

type server struct {
	st *store
	rn *runner
}

func (s *server) handleIndex(w http.ResponseWriter, r *http.Request) {
	render(w, indexTpl, s.st.batches())
}

func (s *server) handleRunBatch(w http.ResponseWriter, r *http.Request) {
	if err := r.ParseForm(); err != nil {
		http.Error(w, err.Error(), http.StatusBadRequest)
		return
	}
	var items []string
	for _, line := range strings.Split(r.FormValue("items"), "\n") {
		if line = strings.TrimSpace(line); line != "" {
			items = append(items, line)
		}
	}
	if len(items) == 0 {
		items = []string{
			"查询用户订单状态 token=abc123 请总结",
			"检索产品文档并给出安装步骤",
			"调用天气工具生成出行建议",
		}
	}
	batch := s.rn.runBatch(items)
	if err := s.st.saveBatch(batch); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
		return
	}
	http.Redirect(w, r, "/batches/"+batch.BatchID, http.StatusSeeOther)
}

func (s *server) handleBatch(w http.ResponseWriter, r *http.Request) {
	b := s.st.batch(r.PathValue("batchID"))
	if b == nil {
		http.NotFound(w, r)
		return
	}
	render(w, batchTpl, b)
}

func (s *server) handleTrace(w http.ResponseWriter, r *http.Request) {
	b, tr := s.st.trace(r.PathValue("batchID"), r.PathValue("traceID"))
	if tr == nil {
		http.NotFound(w, r)
		return
	}
	render(w, traceTpl, traceView{Batch: b, Trace: tr, Roots: buildTree(tr)})
}

func render(w http.ResponseWriter, tpl string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := templates[tpl].ExecuteTemplate(w, "layout", data); err != nil {
		http.Error(w, err.Error(), http.StatusInternalServerError)
	}
}
