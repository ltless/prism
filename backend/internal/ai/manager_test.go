package ai

import (
	"errors"
	"sync/atomic"
	"testing"
)

func TestManagerLoadsLazilyAndUnloadsWhenUnreferenced(t *testing.T) {
	var loads int32
	m := &Manager{load: func(Config) (*Pipeline, error) {
		atomic.AddInt32(&loads, 1)
		return &Pipeline{}, nil
	}}
	if m.Loaded() {
		t.Fatal("manager should start unloaded")
	}

	a, err := m.Acquire()
	if err != nil {
		t.Fatalf("Acquire a: %v", err)
	}
	b, err := m.Acquire()
	if err != nil {
		t.Fatalf("Acquire b: %v", err)
	}
	if a != b {
		t.Fatal("concurrent acquires should share the pipeline")
	}
	if loads != 1 || !m.Loaded() {
		t.Fatalf("loads=%d loaded=%v, want 1/true", loads, m.Loaded())
	}

	m.Release(a)
	if !m.Loaded() {
		t.Fatal("pipeline unloaded while one reference remains")
	}
	m.Release(b)
	if m.Loaded() {
		t.Fatal("pipeline should unload after last release")
	}

	// A later acquire loads a fresh pipeline.
	c, err := m.Acquire()
	if err != nil {
		t.Fatalf("Acquire c: %v", err)
	}
	if loads != 2 {
		t.Fatalf("expected reload, loads=%d", loads)
	}
	m.Release(c)
	if m.Loaded() {
		t.Fatal("pipeline should unload after release")
	}
}

func TestManagerAcquireErrorKeepsManagerUnloaded(t *testing.T) {
	m := &Manager{load: func(Config) (*Pipeline, error) {
		return nil, errors.New("missing model")
	}}
	if _, err := m.Acquire(); err == nil {
		t.Fatal("expected acquire error")
	}
	if m.Loaded() {
		t.Fatal("failed load must not mark pipeline loaded")
	}
}
