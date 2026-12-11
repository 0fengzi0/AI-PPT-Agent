package harness

import (
	"ai-ppt-agent/internal/domain"
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"
	"sync"
	"time"
)

type Limits struct {
	MaxRetries        *int    `json:"maxRetries,omitempty"`
	RequestsUnlimited bool    `json:"requestsUnlimited,omitempty"`
	ImagesUnlimited   bool    `json:"imagesUnlimited,omitempty"`
	Requests          int     `json:"maxRequests"`
	Images            int     `json:"maxImages"`
	EstimateUSD       float64 `json:"maxEstimateUSD"`
	TextUSD           float64 `json:"estimatedTextUSD"`
	ImageUSD          float64 `json:"estimatedImageUSD"`
}
type Step struct {
	ID         string          `json:"id"`
	Kind       string          `json:"kind"`
	Tool       string          `json:"tool,omitempty"`
	Status     string          `json:"status"`
	InputHash  string          `json:"inputHash"`
	Skills     any             `json:"skills"`
	Attempt    int             `json:"attempt"`
	StartedAt  string          `json:"startedAt"`
	FinishedAt string          `json:"finishedAt,omitempty"`
	LeaseUntil string          `json:"leaseUntil"`
	Output     json.RawMessage `json:"output,omitempty"`
	Error      string          `json:"error,omitempty"`
	CacheHit   bool            `json:"cacheHit"`
	Image      bool            `json:"image,omitempty"`
}
type Task struct {
	ID                    string          `json:"id"`
	ProjectID             string          `json:"projectId"`
	Kind                  string          `json:"kind"`
	Status                string          `json:"status"`
	Input                 json.RawMessage `json:"input"`
	Output                json.RawMessage `json:"output,omitempty"`
	Steps                 []Step          `json:"steps"`
	Limits                Limits          `json:"limits"`
	Requests              int             `json:"requests"`
	Images                int             `json:"images"`
	EstimatedUSD          float64         `json:"estimatedUSD"`
	CostBasis             string          `json:"costBasis"`
	RetryCount            int             `json:"retryCount"`
	RetryConfirmedUnknown bool            `json:"retryConfirmedUnknown,omitempty"`
	RetryAllowance        *RetryWork      `json:"retryAllowance,omitempty"`
	Error                 string          `json:"error,omitempty"`
	CreatedAt             string          `json:"createdAt"`
	UpdatedAt             string          `json:"updatedAt"`
}
type Handler func(context.Context, *Execution) (any, error)

const DefaultMaxRetries = 3
const MaxTaskRetries = 10

// RetryWork describes the maximum calls needed by unfinished workflow steps,
// including their existing bounded output-repair path. It never resets usage.
type RetryWork struct {
	Requests int `json:"requests"`
	Images   int `json:"images"`
}

type Runner struct {
	mu               sync.Mutex
	db               *sql.DB
	handlers         map[string]Handler
	active           map[string]context.CancelFunc
	wg               sync.WaitGroup
	closed           bool
	slots            chan struct{}
	authorize        func(string, string, any) error
	validateContract func(any, string, []byte) error
	retryPlanner     func(Task) (RetryWork, error)
}
type Execution struct {
	runner            *Runner
	Task              Task
	AllowUnknownRetry bool
	confirmedUnknown  map[string]bool
	retryRemaining    *RetryWork
}

func New(db *sql.DB) (*Runner, error) {
	r := &Runner{db: db, handlers: map[string]Handler{}, active: map[string]context.CancelFunc{}, slots: make(chan struct{}, 2)}
	if _, e := db.Exec(`CREATE TABLE IF NOT EXISTS harness_tasks(id TEXT PRIMARY KEY,project_id TEXT NOT NULL,payload BLOB NOT NULL,updated_at TEXT NOT NULL);CREATE TABLE IF NOT EXISTS harness_events(sequence INTEGER PRIMARY KEY AUTOINCREMENT,task_id TEXT NOT NULL,type TEXT NOT NULL,payload BLOB NOT NULL,created_at TEXT NOT NULL);`); e != nil {
		return nil, e
	}
	tasks, e := r.List("")
	if e != nil {
		return nil, e
	}
	for _, t := range tasks {
		if t.Status == "running" || t.Status == "queued" {
			t.Status = "interrupted"
			t.Error = "应用曾退出。进行中的远端请求结果未知，请确认后恢复。"
			for i := range t.Steps {
				if t.Steps[i].Status == "running" {
					t.Steps[i].Status = "outcome_unknown"
				}
			}
			if e = r.save(t, "run.interrupted"); e != nil {
				return nil, e
			}
		}
	}
	return r, nil
}
func (r *Runner) Register(kind string, h Handler)                         { r.handlers[kind] = h }
func (r *Runner) SetAuthorizer(authorize func(string, string, any) error) { r.authorize = authorize }

// SetContractValidator installs the runtime skill-contract boundary. Direction
// is either input or output; validation runs before charging and before a
// successful output can be persisted or reused.
func (r *Runner) SetContractValidator(validate func(any, string, []byte) error) {
	r.validateContract = validate
}
func (r *Runner) SetRetryPlanner(plan func(Task) (RetryWork, error)) { r.retryPlanner = plan }
func (r *Runner) save(t Task, event string) error {
	t.UpdatedAt = time.Now().UTC().Format(time.RFC3339Nano)
	b, e := json.Marshal(t)
	if e != nil {
		return e
	}
	tx, e := r.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("INSERT INTO harness_tasks VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET payload=excluded.payload,updated_at=excluded.updated_at", t.ID, t.ProjectID, b, t.UpdatedAt); e != nil {
		return e
	}
	if _, e = tx.Exec("INSERT INTO harness_events(task_id,type,payload,created_at) VALUES(?,?,?,?)", t.ID, event, b, t.UpdatedAt); e != nil {
		return e
	}
	return tx.Commit()
}
func (r *Runner) Get(id string) (Task, error) {
	var b []byte
	var t Task
	e := r.db.QueryRow("SELECT payload FROM harness_tasks WHERE id=?", id).Scan(&b)
	if e != nil {
		return t, fmt.Errorf("RUN_NOT_FOUND")
	}
	e = json.Unmarshal(b, &t)
	return t, e
}
func (r *Runner) List(project string) ([]Task, error) {
	query := "SELECT payload FROM harness_tasks"
	args := []any{}
	if project != "" {
		query += " WHERE project_id=?"
		args = append(args, project)
	}
	query += " ORDER BY updated_at DESC LIMIT 100"
	rows, e := r.db.Query(query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []Task{}
	for rows.Next() {
		var b []byte
		var t Task
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		if e = json.Unmarshal(b, &t); e != nil {
			return nil, e
		}
		out = append(out, t)
	}
	return out, rows.Err()
}
func (limits Limits) validate() error {
	if limits.MaxRetries != nil && (*limits.MaxRetries < 0 || *limits.MaxRetries > MaxTaskRetries) {
		return fmt.Errorf("RETRY_INVALID: 可重试次数须为0至%d的整数", MaxTaskRetries)
	}
	if (!limits.RequestsUnlimited && (limits.Requests < 1 || limits.Requests > 500)) || limits.Requests < 0 || limits.Images < 0 || (!limits.ImagesUnlimited && limits.Images > 200) || limits.EstimateUSD < 0 || limits.TextUSD < 0 || limits.ImageUSD < 0 {
		return fmt.Errorf("BUDGET_INVALID")
	}
	if limits.EstimateUSD > 0 && (limits.TextUSD <= 0 || limits.ImageUSD <= 0) {
		return fmt.Errorf("BUDGET_PRICE_REQUIRED: 金额限额需要填写自有服务的调用估价")
	}
	return nil
}

func (limits Limits) RetryLimit() int {
	if limits.MaxRetries == nil {
		return DefaultMaxRetries
	}
	return *limits.MaxRetries
}

// UpdateLimits changes only a stopped task. Counts, checkpoints and the audit
// trail remain intact, including requests whose remote outcome is unknown.
func (r *Runner) UpdateLimits(id string, limits Limits) (Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Task{}, fmt.Errorf("RUNNER_CLOSED")
	}
	if r.active[id] != nil {
		return Task{}, fmt.Errorf("RUN_ACTIVE")
	}
	if err := limits.validate(); err != nil {
		return Task{}, err
	}
	t, err := r.Get(id)
	if err != nil {
		return t, err
	}
	if t.Status == "succeeded" {
		return t, fmt.Errorf("RUN_ALREADY_COMPLETE")
	}
	if (!limits.RequestsUnlimited && limits.Requests < t.Requests) || (!limits.ImagesUnlimited && limits.Images < t.Images) || (limits.EstimateUSD > 0 && limits.EstimateUSD < t.EstimatedUSD) {
		return t, fmt.Errorf("BUDGET_BELOW_USAGE: 新上限不能低于已使用量")
	}
	if limits.MaxRetries == nil {
		limits.MaxRetries = t.Limits.MaxRetries
	}
	if limits.RetryLimit() < t.RetryCount {
		return t, fmt.Errorf("RETRY_BELOW_USAGE: 可重试次数不能低于已重试次数")
	}
	t.Limits = limits
	if limits.TextUSD > 0 || limits.ImageUSD > 0 {
		t.CostBasis = "user-estimate-not-invoice"
	} else {
		t.CostBasis = "unknown"
	}
	return t, r.save(t, "run.limits_updated")
}

func (r *Runner) Start(project, kind string, input any, limits Limits) (Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Task{}, fmt.Errorf("RUNNER_CLOSED")
	}
	if r.handlers[kind] == nil {
		return Task{}, fmt.Errorf("WORKFLOW_NOT_FOUND")
	}
	if err := limits.validate(); err != nil {
		return Task{}, err
	}
	b, e := json.Marshal(input)
	if e != nil {
		return Task{}, e
	}
	t := Task{ID: domain.ID("run"), ProjectID: project, Kind: kind, Status: "queued", Input: b, Limits: limits, Steps: []Step{}, CostBasis: "unknown", CreatedAt: time.Now().UTC().Format(time.RFC3339Nano)}
	if limits.TextUSD > 0 || limits.ImageUSD > 0 {
		t.CostBasis = "user-estimate-not-invoice"
	}
	if e = r.save(t, "run.queued"); e != nil {
		return Task{}, e
	}
	r.launch(t, false)
	return t, nil
}
func (r *Runner) launch(t Task, allowUnknown bool, retryWork ...RetryWork) {
	ctx, cancel := context.WithCancel(context.Background())
	r.active[t.ID] = cancel
	r.wg.Add(1)
	go func() {
		defer r.wg.Done()
		defer func() { r.mu.Lock(); delete(r.active, t.ID); r.mu.Unlock(); cancel() }()
		select {
		case r.slots <- struct{}{}:
			defer func() { <-r.slots }()
		case <-ctx.Done():
			t.Status = "cancelled"
			_ = r.save(t, "run.cancelled")
			return
		}
		t.Status = "running"
		if e := r.save(t, "run.started"); e != nil {
			return
		}
		x := &Execution{runner: r, Task: t, AllowUnknownRetry: allowUnknown, confirmedUnknown: map[string]bool{}}
		if len(retryWork) > 0 {
			work := retryWork[0]
			x.retryRemaining = &work
		}
		if allowUnknown {
			for _, step := range t.Steps {
				if step.Status == "outcome_unknown" {
					x.confirmedUnknown[step.ID] = true
				}
			}
		}
		out, e := r.handlers[t.Kind](ctx, x)
		if e != nil {
			x.Task.Error = e.Error()
			x.Task.Status = "failed"
			if ctx.Err() != nil {
				x.Task.Status = "cancelled"
			}
		} else {
			x.Task.Status = "succeeded"
			x.Task.Output, _ = json.Marshal(out)
		}
		_ = r.save(x.Task, "run."+x.Task.Status)
	}()
}
func (r *Runner) Resume(id string, confirmUnknown bool) (Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Task{}, fmt.Errorf("RUNNER_CLOSED")
	}
	if r.active[id] != nil {
		return Task{}, fmt.Errorf("RUN_ACTIVE")
	}
	t, e := r.Get(id)
	if e != nil {
		return t, e
	}
	if t.Status == "succeeded" {
		return t, fmt.Errorf("RUN_ALREADY_COMPLETE")
	}
	for _, step := range t.Steps {
		if step.Status == "outcome_unknown" && !confirmUnknown {
			return t, fmt.Errorf("OUTCOME_UNKNOWN: 需明确确认可能重复计费后再恢复")
		}
	}
	if r.handlers[t.Kind] == nil {
		return t, fmt.Errorf("WORKFLOW_NOT_FOUND")
	}
	t.Status = "queued"
	t.Error = ""
	if e = r.save(t, "run.resumed"); e != nil {
		return t, e
	}
	r.launch(t, confirmUnknown)
	return t, nil
}

// Retry starts one explicitly requested retry round. Validate every rejection
// before saving allowance/count changes, then record and launch under one lock.
// Resume and UpdateLimits remain available to older clients.
func (r *Runner) Retry(id string, confirmUnknown bool, maxRetries *int, expectedRetryCount ...int) (Task, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return Task{}, fmt.Errorf("RUNNER_CLOSED")
	}
	if r.active[id] != nil {
		return Task{}, fmt.Errorf("RUN_ACTIVE")
	}
	t, err := r.Get(id)
	if err != nil {
		return t, err
	}
	if t.Status == "succeeded" {
		return t, fmt.Errorf("RUN_ALREADY_COMPLETE")
	}
	if t.Status == "running" || t.Status == "queued" {
		return t, fmt.Errorf("RUN_ACTIVE")
	}
	if t.Status != "failed" && t.Status != "cancelled" && t.Status != "interrupted" {
		return t, fmt.Errorf("RUN_NOT_RETRYABLE")
	}
	if len(expectedRetryCount) > 0 && expectedRetryCount[0] != t.RetryCount {
		return t, fmt.Errorf("RETRY_CONFLICT: 任务已重试，请刷新后查看最新进度")
	}
	retryLimit := t.Limits.RetryLimit()
	if maxRetries != nil {
		if *maxRetries < 0 || *maxRetries > MaxTaskRetries {
			return t, fmt.Errorf("RETRY_INVALID: 可重试次数须为0至%d的整数", MaxTaskRetries)
		}
		retryLimit = *maxRetries
	}
	unknown := false
	for _, step := range t.Steps {
		if step.Status == "outcome_unknown" {
			unknown = true
		}
	}
	if unknown && !confirmUnknown {
		return t, fmt.Errorf("OUTCOME_UNKNOWN: 上次请求可能已完成，需明确确认可能重复计费后再重试")
	}
	if t.RetryCount >= retryLimit {
		return t, fmt.Errorf("RETRY_EXHAUSTED: 已用完本任务的%d次重试，请检查任务设置", retryLimit)
	}
	if r.handlers[t.Kind] == nil {
		return t, fmt.Errorf("WORKFLOW_NOT_FOUND")
	}
	// Fallback for legacy/custom workflows: grant at most one original finite
	// allowance. Application workflows provide a precise unfinished-step plan.
	work := RetryWork{Requests: max(1, min(500, t.Limits.Requests))}
	work.Images = min(work.Requests, min(200, t.Limits.Images))
	// Older unlimited-image tasks may have no numeric image allowance.
	for _, step := range t.Steps {
		if step.Status != "succeeded" && (step.Image || strings.HasPrefix(step.Kind, "image")) {
			work.Images = max(work.Images, 1)
		}
	}
	if r.retryPlanner != nil {
		work, err = r.retryPlanner(t)
		if err != nil {
			return t, err
		}
	}
	if work.Requests < 0 || work.Requests > 500 || work.Images < 0 || work.Images > 200 || work.Images > work.Requests {
		return t, fmt.Errorf("RETRY_WORK_INVALID")
	}
	t.Limits.Requests = max(t.Limits.Requests, t.Requests+work.Requests)
	t.Limits.Images = max(t.Limits.Images, t.Images+work.Images)
	t.Limits.MaxRetries = &retryLimit
	if t.Limits.EstimateUSD > 0 {
		remainingUSD := float64(work.Requests-work.Images)*t.Limits.TextUSD + float64(work.Images)*t.Limits.ImageUSD
		t.Limits.EstimateUSD = max(t.Limits.EstimateUSD, t.EstimatedUSD+remainingUSD)
	}
	t.RetryCount++
	t.RetryConfirmedUnknown = unknown && confirmUnknown
	t.RetryAllowance = &work
	t.Status, t.Error = "queued", ""
	if err = r.save(t, "run.retry_requested"); err != nil {
		return t, err
	}
	r.launch(t, unknown && confirmUnknown, work)
	return t, nil
}
func (r *Runner) Cancel(id string) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	cancel := r.active[id]
	if cancel == nil {
		return fmt.Errorf("RUN_NOT_ACTIVE")
	}
	cancel()
	return nil
}

// WithProjectIdle excludes task starts and resumes while project data is removed.
// Check active execution rather than the limited history page or terminal status:
// a worker may still be finishing after saving its final status.
func (r *Runner) WithProjectIdle(project string, fn func() error) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	for id := range r.active {
		task, e := r.Get(id)
		if e != nil {
			return e
		}
		if task.ProjectID == project {
			return fmt.Errorf("PROJECT_BUSY: 项目有正在执行或排队的任务，请先取消并等待任务结束后再删除")
		}
	}
	return fn()
}

// DeleteProjectRecords joins the project's catalog transaction. The caller
// must hold WithProjectIdle until that transaction commits or rolls back.
func (r *Runner) DeleteProjectRecords(tx *sql.Tx, project string) error {
	if _, e := tx.Exec("DELETE FROM harness_events WHERE task_id IN (SELECT id FROM harness_tasks WHERE project_id=?)", project); e != nil {
		return e
	}
	_, e := tx.Exec("DELETE FROM harness_tasks WHERE project_id=?", project)
	return e
}

func (r *Runner) Close() {
	r.mu.Lock()
	r.closed = true
	for _, cancel := range r.active {
		cancel()
	}
	r.mu.Unlock()
	r.wg.Wait()
}
func (x *Execution) Step(ctx context.Context, id, kind, hash string, skills any, image bool, fn func(context.Context) (any, error)) (json.RawMessage, error) {
	return x.StepWithTool(ctx, id, kind, "", hash, skills, image, fn)
}

func (x *Execution) StepWithTool(ctx context.Context, id, kind, tool, hash string, skills any, image bool, fn func(context.Context) (any, error)) (json.RawMessage, error) {
	return x.step(ctx, id, kind, tool, hash, skills, image, nil, fn)
}

// StepWithContract is the application workflow entry point for model/tool
// calls bound to versioned skills. The supplied input is the exact JSON
// payload represented by those skills' input contracts.
func (x *Execution) StepWithContract(ctx context.Context, id, kind, tool, hash string, skills any, image bool, input any, fn func(context.Context) (any, error)) (json.RawMessage, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	inputJSON, err := json.Marshal(input)
	if err != nil {
		return nil, fmt.Errorf("SKILL_CONTRACT_INPUT_INVALID: %w", err)
	}
	if x.runner.validateContract == nil {
		return nil, fmt.Errorf("SKILL_CONTRACT_VALIDATOR_UNAVAILABLE")
	}
	if err = x.runner.validateContract(skills, "input", inputJSON); err != nil {
		return nil, err
	}
	contractIdentity, err := json.Marshal(skills)
	if err != nil {
		return nil, fmt.Errorf("SKILL_BINDING_INVALID: %w", err)
	}
	b := json.RawMessage(inputJSON)
	bound := sha256.New()
	bound.Write([]byte(hash))
	bound.Write([]byte{0})
	bound.Write(inputJSON)
	bound.Write([]byte{0})
	bound.Write(contractIdentity)
	return x.step(ctx, id, kind, tool, hex.EncodeToString(bound.Sum(nil)), skills, image, &b, fn)
}

func (x *Execution) step(ctx context.Context, id, kind, tool, hash string, skills any, image bool, contractInput *json.RawMessage, fn func(context.Context) (any, error)) (json.RawMessage, error) {
	if e := ctx.Err(); e != nil {
		return nil, e
	}
	if x.runner.validateContract != nil && contractInput == nil {
		return nil, fmt.Errorf("SKILL_CONTRACT_INPUT_REQUIRED")
	}
	if x.runner.authorize != nil {
		if e := x.runner.authorize(kind, tool, skills); e != nil {
			return nil, e
		}
	}
	index := -1
	attempt := 1
	for i, s := range x.Task.Steps {
		if s.ID == id {
			index = i
			if s.InputHash != hash || s.Tool != tool {
				return nil, fmt.Errorf("CHECKPOINT_INPUT_CHANGED: 输入或技能发生变化，需要重新创建任务")
			}
			if s.Status == "succeeded" {
				if x.runner.validateContract != nil {
					if e := x.runner.validateContract(skills, "output", s.Output); e != nil {
						x.Task.Steps[i].Status = "failed"
						x.Task.Steps[i].Error = "CHECKPOINT_CONTRACT_INVALID: " + e.Error()
						x.Task.Steps[i].CacheHit = false
						_ = x.runner.save(x.Task, "step.contract_failed")
						return nil, fmt.Errorf("CHECKPOINT_CONTRACT_INVALID: %w", e)
					}
				}
				x.Task.Steps[i].CacheHit = true
				_ = x.runner.save(x.Task, "step.cache_hit")
				return s.Output, nil
			}
			if s.Status == "outcome_unknown" {
				if !x.confirmedUnknown[id] {
					return nil, fmt.Errorf("OUTCOME_UNKNOWN")
				}
				// Confirmation only covers this previously unknown attempt. A new
				// ambiguous result must stop and ask again, even within one round.
				delete(x.confirmedUnknown, id)
			}
			attempt = s.Attempt + 1
			break
		}
	}
	// Explicit unlimited flags remain intact. A manual retry round still has
	// a separate finite allowance, including for older/custom handlers.
	if x.retryRemaining != nil && (x.retryRemaining.Requests <= 0 || (image && x.retryRemaining.Images <= 0)) {
		return nil, fmt.Errorf("RETRY_WORK_EXHAUSTED: 本轮未完成步骤的重试额度已用完")
	}
	price := x.Task.Limits.TextUSD
	if image {
		price = x.Task.Limits.ImageUSD
	}
	if (!x.Task.Limits.RequestsUnlimited && x.Task.Requests+1 > x.Task.Limits.Requests) || (image && !x.Task.Limits.ImagesUnlimited && x.Task.Images+1 > x.Task.Limits.Images) || (x.Task.Limits.EstimateUSD > 0 && x.Task.EstimatedUSD+price > x.Task.Limits.EstimateUSD+1e-9) {
		return nil, fmt.Errorf("BUDGET_EXCEEDED: 已达到请求数、图片数或估算金额上限")
	}
	x.Task.Requests++
	if x.retryRemaining != nil {
		x.retryRemaining.Requests--
		if image {
			x.retryRemaining.Images--
		}
	}
	if image {
		x.Task.Images++
	}
	x.Task.EstimatedUSD += price
	s := Step{ID: id, Kind: kind, Tool: tool, Status: "running", InputHash: hash, Skills: skills, Attempt: attempt, Image: image, StartedAt: time.Now().UTC().Format(time.RFC3339Nano), LeaseUntil: time.Now().Add(35 * time.Minute).UTC().Format(time.RFC3339Nano)}
	if index < 0 {
		x.Task.Steps = append(x.Task.Steps, s)
		index = len(x.Task.Steps) - 1
	} else {
		x.Task.Steps[index] = s
	}
	if e := x.runner.save(x.Task, "step.started"); e != nil {
		return nil, e
	}
	out, e := fn(ctx)
	step := &x.Task.Steps[index]
	step.FinishedAt = time.Now().UTC().Format(time.RFC3339Nano)
	if e != nil {
		// Failed model outputs are evidence for a bounded repair, never a
		// successful checkpoint. Earlier attempts remain in harness_events.
		if out != nil {
			step.Output, _ = json.Marshal(out)
		}
		step.Status = "failed"
		step.Error = e.Error()
		if ctx.Err() != nil || stringsContainsUnknown(e.Error()) {
			step.Status = "outcome_unknown"
		}
		_ = x.runner.save(x.Task, "step."+step.Status)
		return nil, e
	}
	step.Output, e = json.Marshal(out)
	if e != nil {
		step.Status = "failed"
		step.Error = "STEP_OUTPUT_INVALID: " + e.Error()
		_ = x.runner.save(x.Task, "step.failed")
		return nil, e
	}
	if x.runner.validateContract != nil {
		if e = x.runner.validateContract(skills, "output", step.Output); e != nil {
			step.Status = "failed"
			step.Error = e.Error()
			_ = x.runner.save(x.Task, "step.failed")
			return nil, e
		}
	}
	step.Status = "succeeded"
	if e = x.runner.save(x.Task, "step.completed"); e != nil {
		return nil, e
	}
	return step.Output, nil
}
func stringsContainsUnknown(s string) bool {
	return strings.HasPrefix(s, "PROVIDER_INTERRUPTED:") || strings.HasPrefix(s, "PROVIDER_NETWORK_FAILED:")
}
func (x *Execution) Checkpoint(id string, output any) error {
	b, e := json.Marshal(output)
	if e != nil {
		return e
	}
	for i := range x.Task.Steps {
		if x.Task.Steps[i].ID == id {
			x.Task.Steps[i].Output = b
			return x.runner.save(x.Task, "step.checkpoint")
		}
	}
	return fmt.Errorf("STEP_NOT_FOUND")
}
