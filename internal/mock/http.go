package mock

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"

	"qcrouter/internal/domain"
)

// NewHTTPHandler 暴露本地 mock 的 HTTP 接口：
//
//	GET  /models                       返回模型目录
//	POST /evaluate                     body: {"model": ModelInfo, "sample": Sample}
//
// 仅用于本地接入，不访问任何外部服务。
func NewHTTPHandler(p *LocalProvider) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /models", func(w http.ResponseWriter, _ *http.Request) {
		models, _ := p.Models(context.Background())
		writeJSON(w, http.StatusOK, models)
	})
	mux.HandleFunc("POST /evaluate", func(w http.ResponseWriter, r *http.Request) {
		var req struct {
			Model  domain.ModelInfo `json:"model"`
			Sample domain.Sample    `json:"sample"`
		}
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
			return
		}
		res, err := p.Evaluate(r.Context(), req.Model, req.Sample)
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": err.Error()})
			return
		}
		writeJSON(w, http.StatusOK, res)
	})
	return mux
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// HTTPProvider 通过本地 HTTP mock 服务获取通过率与费用，
// 与 LocalProvider 共享同一套确定性 mock 语义。
type HTTPProvider struct {
	baseURL string
	client  *http.Client
}

func NewHTTPProvider(baseURL string) *HTTPProvider {
	return &HTTPProvider{baseURL: strings.TrimRight(baseURL, "/"), client: http.DefaultClient}
}

func (p *HTTPProvider) Source() string { return "local-mock+http://" + p.baseURL }

func (p *HTTPProvider) Models(ctx context.Context) ([]domain.ModelInfo, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, p.baseURL+"/models", nil)
	if err != nil {
		return nil, err
	}
	resp, err := p.client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	var models []domain.ModelInfo
	if err := json.NewDecoder(resp.Body).Decode(&models); err != nil {
		return nil, err
	}
	return models, nil
}

func (p *HTTPProvider) Evaluate(ctx context.Context, model domain.ModelInfo, sample domain.Sample) (domain.EvaluateResult, error) {
	body, err := json.Marshal(struct {
		Model  domain.ModelInfo `json:"model"`
		Sample domain.Sample    `json:"sample"`
	}{Model: model, Sample: sample})
	if err != nil {
		return domain.EvaluateResult{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, p.baseURL+"/evaluate", strings.NewReader(string(body)))
	if err != nil {
		return domain.EvaluateResult{}, err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := p.client.Do(req)
	if err != nil {
		return domain.EvaluateResult{}, err
	}
	defer resp.Body.Close()
	var result domain.EvaluateResult
	if err := json.NewDecoder(resp.Body).Decode(&result); err != nil {
		return domain.EvaluateResult{}, err
	}
	result.MockSource = p.Source()
	return result, nil
}
