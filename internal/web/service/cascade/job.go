package cascade

import (
	"context"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/mhsanaei/3x-ui/v3/internal/logger"
	"github.com/mhsanaei/3x-ui/v3/internal/util/common"
)

const (
	JobRunning = "running"
	JobSuccess = "success"
	JobFailed  = "failed"

	StepPending = "pending"
	StepRunning = "running"
	StepDone    = "done"
	StepFailed  = "failed"

	jobTimeout  = 40 * time.Minute
	jobLogLimit = 600
)

type JobStep struct {
	Key    string `json:"key"`
	Status string `json:"status"`
}

type Note struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params"`
}

type Job struct {
	ID         string    `json:"id"`
	Kind       string    `json:"kind"`
	Node       string    `json:"node"`
	Status     string    `json:"status"`
	Error      string    `json:"error"`
	Steps      []JobStep `json:"steps"`
	Warnings   []Note    `json:"warnings"`
	Log        []string  `json:"log"`
	StartedAt  int64     `json:"startedAt"`
	FinishedAt int64     `json:"finishedAt"`
}

type JobManager struct {
	mu      sync.Mutex
	current *Job
	counter int
}

type Reporter struct {
	manager *JobManager
	job     *Job
}

var Jobs = &JobManager{}

func (m *JobManager) Running() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current != nil && m.current.Status == JobRunning
}

func (m *JobManager) Current() *Job {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil {
		return nil
	}
	snapshot := *m.current
	snapshot.Steps = slices.Clone(m.current.Steps)
	snapshot.Warnings = slices.Clone(m.current.Warnings)
	snapshot.Log = slices.Clone(m.current.Log)
	return &snapshot
}

func (m *JobManager) Start(kind, node string, steps []string, run func(context.Context, *Reporter) error) (*Job, error) {
	m.mu.Lock()
	if m.current != nil && m.current.Status == JobRunning {
		m.mu.Unlock()
		return nil, common.NewError("another node operation is already running")
	}
	m.counter++
	job := &Job{
		ID:        strconv.FormatInt(time.Now().Unix(), 10) + "-" + strconv.Itoa(m.counter),
		Kind:      kind,
		Node:      node,
		Status:    JobRunning,
		Steps:     []JobStep{},
		Warnings:  []Note{},
		Log:       []string{},
		StartedAt: time.Now().UnixMilli(),
	}
	for _, key := range steps {
		job.Steps = append(job.Steps, JobStep{Key: key, Status: StepPending})
	}
	m.current = job
	m.mu.Unlock()

	reporter := &Reporter{manager: m, job: job}
	common.GoRecover("cascade-job", func() {
		ctx, cancel := context.WithTimeout(context.Background(), jobTimeout)
		defer cancel()
		err := common.NewError("node operation stopped unexpectedly")
		defer func() { reporter.finish(err) }()
		err = run(ctx, reporter)
	})
	return m.Current(), nil
}

func (r *Reporter) Step(key string) {
	if r == nil {
		return
	}
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	for i := range r.job.Steps {
		switch {
		case r.job.Steps[i].Key == key:
			r.job.Steps[i].Status = StepRunning
		case r.job.Steps[i].Status == StepRunning:
			r.job.Steps[i].Status = StepDone
		}
	}
}

func (r *Reporter) Log(line string) {
	if r == nil {
		return
	}
	logger.Info("cascade: ", line)
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	r.job.Log = append(r.job.Log, line)
	if extra := len(r.job.Log) - jobLogLimit; extra > 0 {
		r.job.Log = r.job.Log[extra:]
	}
}

func (r *Reporter) Warn(code string, params map[string]string) {
	if r == nil {
		return
	}
	logger.Warning("cascade: ", code, " ", params)
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	r.job.Warnings = append(r.job.Warnings, Note{Code: code, Params: params})
}

func (r *Reporter) finish(err error) {
	r.manager.mu.Lock()
	defer r.manager.mu.Unlock()
	r.job.FinishedAt = time.Now().UnixMilli()
	final := StepDone
	r.job.Status = JobSuccess
	if err != nil {
		final = StepFailed
		r.job.Status = JobFailed
		r.job.Error = err.Error()
		logger.Warning("cascade: job failed: ", err)
	}
	for i := range r.job.Steps {
		if r.job.Steps[i].Status == StepRunning {
			r.job.Steps[i].Status = final
		}
	}
}
