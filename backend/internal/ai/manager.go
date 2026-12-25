package ai

import (
	"log"
	"sync"
)

// Manager reference-counts a lazily loaded Pipeline. The first Acquire loads
// the models; the last Release destroys sessions and unloads the ORT DLL so
// the process keeps no idle AI memory resident.
type Manager struct {
	cfg  Config
	load func(Config) (*Pipeline, error)

	mu      sync.Mutex
	current *Pipeline
	refs    int
}

// NewWorkerManager lazily loads the RAM++ + CLIP vision pipeline.
func NewWorkerManager(cfg Config) *Manager {
	return &Manager{cfg: cfg, load: LoadWorker}
}

// NewSearchManager lazily loads the CLIP text encoder.
func NewSearchManager(cfg Config) *Manager {
	return &Manager{cfg: cfg, load: LoadSearch}
}

// Acquire returns a loaded pipeline and increments its refcount. Callers MUST
// call Release with the same pipeline.
func (m *Manager) Acquire() (*Pipeline, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current == nil {
		p, err := m.load(m.cfg)
		if err != nil {
			return nil, err
		}
		m.current = p
	}
	m.refs++
	return m.current, nil
}

// Release decrements the refcount and immediately unloads the pipeline when
// no work remains.
func (m *Manager) Release(p *Pipeline) {
	if p == nil {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.current != p {
		return
	}
	m.refs--
	if m.refs <= 0 {
		m.refs = 0
		m.current = nil
		p.Close()
		log.Printf("[ai] pipeline unloaded (no pending work)")
	}
}

// Loaded reports whether the pipeline is currently resident (for tests/status).
func (m *Manager) Loaded() bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return m.current != nil
}
