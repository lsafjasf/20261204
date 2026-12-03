// Package hedge 用 Go 1.24 标准库实现主备模型的对冲调用（hedged request）。
// 只接受首个同时满足统一 Schema 与权限边界的结果；另一路立即取消，
// 取消产生的实际消耗通过资源页回查并计入成本审计，但不会重复计费。
package hedge

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"time"

	"hedge/internal/billing"
	"hedge/internal/mockserver"
	"hedge/internal/schema"
)

// Endpoint 描述一路模型的 HTTP 入口。
type Endpoint struct {
	Role string
	URL  string
}

// Config 是对冲客户端配置。
type Config struct {
	Primary    Endpoint
	Backup     Endpoint
	HedgeDelay time.Duration
	HTTPClient *http.Client
}

// BranchOutcome 记录单路调用的最终状态。
type BranchOutcome struct {
	Role     string
	Model    string
	Response *schema.Response
	Usage    *schema.Usage
	Canceled bool
	Err      error
}

// Result 是对冲调用的对外结果。
type Result struct {
	Winner        *schema.Response
	WinnerRole    string
	HedgeLaunched bool
	Branches      map[string]BranchOutcome
}

// Client 执行对冲调用并把资源与计费事件写入账本。
type Client struct {
	cfg    Config
	ledger *billing.Ledger
}

// New 创建对冲客户端。
func New(cfg Config, ledger *billing.Ledger) *Client {
	if cfg.HTTPClient == nil {
		cfg.HTTPClient = http.DefaultClient
	}
	return &Client{cfg: cfg, ledger: ledger}
}

// Do 执行一次主备对冲调用。
func (c *Client) Do(parent context.Context, req schema.Request) (*Result, error) {
	if err := schema.ValidateRequest(req); err != nil {
		return nil, err
	}
	c.ledger.StartRecord(req.RequestID, c.cfg.HedgeDelay)

	ctx, cancel := context.WithCancel(parent)
	defer cancel()

	outcomes := make(chan BranchOutcome, 2)
	var wg sync.WaitGroup
	launch := func(endpoint Endpoint) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			outcomes <- c.runBranch(ctx, endpoint, req)
		}()
	}

	launch(c.cfg.Primary)

	var backupLaunched atomic.Bool
	timer := time.NewTimer(c.cfg.HedgeDelay)
	defer timer.Stop()

	var pending []BranchOutcome
	inFlight := 1
	for {
		select {
		case outcome := <-outcomes:
			inFlight--
			if outcome.Err == nil && outcome.Response != nil {
				cancel()
				wg.Wait()
				for {
					select {
					case remaining := <-outcomes:
						pending = append(pending, remaining)
					default:
						return c.finish(req, outcome, pending, &backupLaunched), nil
					}
				}
			}
			pending = append(pending, outcome)
			if len(pending) == 2 {
				wg.Wait()
				return nil, joinErrors(pending)
			}
			if outcome.Role == c.cfg.Primary.Role && backupLaunched.CompareAndSwap(false, true) {
				// 主路在对冲阈值前就失败：立即补拉备用路，不再等待定时器。
				timer.Stop()
				launch(c.cfg.Backup)
				inFlight++
			}
		case <-timer.C:
			if backupLaunched.CompareAndSwap(false, true) {
				launch(c.cfg.Backup)
				inFlight++
			}
		case <-parent.Done():
			cancel()
			wg.Wait()
			return nil, parent.Err()
		}
		if inFlight == 0 {
			return nil, joinErrors(pending)
		}
	}
}

func (c *Client) finish(req schema.Request, winner BranchOutcome, losers []BranchOutcome, backupLaunched *atomic.Bool) *Result {
	all := append([]BranchOutcome{winner}, losers...)
	branchMap := map[string]BranchOutcome{}
	for _, outcome := range all {
		branchMap[outcome.Role] = outcome
	}

	c.recordBranches(req, winner, branchMap)

	return &Result{
		Winner:        winner.Response,
		WinnerRole:    winner.Role,
		HedgeLaunched: backupLaunched.Load(),
		Branches:      branchMap,
	}
}

func (c *Client) runBranch(ctx context.Context, endpoint Endpoint, req schema.Request) BranchOutcome {
	outcome := BranchOutcome{Role: endpoint.Role}

	body, err := json.Marshal(req)
	if err != nil {
		outcome.Err = err
		return outcome
	}
	httpReq, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint.URL+"/v1/chat", bytes.NewReader(body))
	if err != nil {
		outcome.Err = err
		return outcome
	}
	httpReq.Header.Set("Content-Type", "application/json")

	resp, err := c.cfg.HTTPClient.Do(httpReq)
	if err != nil {
		outcome.Canceled = errors.Is(ctx.Err(), context.Canceled)
		outcome.Err = err
		c.collectCanceledUsage(ctx, endpoint, req.RequestID, &outcome)
		return outcome
	}
	defer resp.Body.Close()

	if resp.StatusCode != http.StatusOK {
		outcome.Err = fmt.Errorf("hedge: %s returned status %d", endpoint.Role, resp.StatusCode)
		return outcome
	}

	var modelResp schema.Response
	if err := json.NewDecoder(resp.Body).Decode(&modelResp); err != nil {
		outcome.Err = err
		return outcome
	}
	if err := schema.ValidateResponse(modelResp, req); err != nil {
		outcome.Err = err
		outcome.Model = modelResp.Model
		return outcome
	}

	usage := modelResp.Usage
	outcome.Response = &modelResp
	outcome.Model = modelResp.Model
	outcome.Usage = &usage
	return outcome
}

// collectCanceledUsage 在请求被对冲胜出方取消后，通过资源页回查实际消耗。
func (c *Client) collectCanceledUsage(parent context.Context, endpoint Endpoint, requestID string, outcome *BranchOutcome) {
	if !outcome.Canceled {
		return
	}
	queryCtx, cancel := context.WithTimeout(context.WithoutCancel(parent), 2*time.Second)
	defer cancel()
	page, err := mockserver.FetchResourcePage(queryCtx, endpoint.URL, requestID)
	if err != nil || len(page.Records) == 0 {
		return
	}
	record := page.Records[len(page.Records)-1]
	usage := record.Usage
	outcome.Usage = &usage
	outcome.Model = record.Model
}

func (c *Client) recordBranches(req schema.Request, winner BranchOutcome, branches map[string]BranchOutcome) {
	for role, outcome := range branches {
		usage := schema.Usage{}
		if outcome.Usage != nil {
			usage = *outcome.Usage
		} else if outcome.Response != nil {
			usage = outcome.Response.Usage
		}
		note := ""
		if outcome.Canceled {
			note = "canceled after peer won"
		} else if outcome.Err != nil {
			note = "rejected: " + outcome.Err.Error()
		}
		model := outcome.Model
		if model == "" && outcome.Response != nil {
			model = outcome.Response.Model
		}
		c.ledger.AddBranch(req.RequestID, role, model, usage, outcome.Canceled, note)
	}

	c.ledger.MarkWinner(req.RequestID, winner.Role, winner.Model)

	price := c.ledger.Price(winner.Model)
	amount := price.Cost(winner.Response.Usage)
	// 胜出方按实际消耗出账；对落败方再次出账会被账本拦截并留审计。
	if err := c.ledger.Charge(req.RequestID, winner.Model, amount); err != nil {
		_ = err
	}

	// 显式演示重复生成不会重复计费：尝试对落败方出账必须被拒绝。
	for role, outcome := range branches {
		if role == winner.Role || outcome.Usage == nil {
			continue
		}
		loserAmount := c.ledger.Price(outcome.Model).Cost(*outcome.Usage)
		_ = c.ledger.Charge(req.RequestID, outcome.Model, loserAmount)
	}
}

func joinErrors(outcomes []BranchOutcome) error {
	joined := errors.New("hedge: all branches failed")
	for _, outcome := range outcomes {
		if outcome.Err != nil {
			joined = fmt.Errorf("%w; %s: %v", joined, outcome.Role, outcome.Err)
		}
	}
	return joined
}
