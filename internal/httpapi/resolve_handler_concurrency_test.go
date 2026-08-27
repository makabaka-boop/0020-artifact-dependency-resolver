package httpapi

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"artifactrepo/internal/resolve"
	"artifactrepo/internal/store"
)

const concurrentResolveDependencyCount = 4096

type concurrentResolveBarrier struct {
	mu      sync.Mutex
	arrived int
	release chan struct{}
}

func newConcurrentResolveBarrier() *concurrentResolveBarrier {
	return &concurrentResolveBarrier{release: make(chan struct{})}
}

func (b *concurrentResolveBarrier) wait(ctx context.Context) error {
	b.mu.Lock()
	b.arrived++
	if b.arrived == 2 {
		close(b.release)
	}
	release := b.release
	b.mu.Unlock()

	select {
	case <-release:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

type concurrentResolveStore struct {
	artifacts       map[string]*store.Artifact
	dependencies    map[int64][]store.Dependency
	dependencyStep  map[string]int
	steps           []*concurrentResolveBarrier
	rootArrived     chan string
	releaseRoots    chan struct{}
	rootCalls       atomic.Int64
	getCalls        atomic.Int64
	dependencyCalls atomic.Int64
	listCalls       atomic.Int64
}

func newConcurrentResolveStore() *concurrentResolveStore {
	f := &concurrentResolveStore{
		artifacts:      make(map[string]*store.Artifact, 2*(concurrentResolveDependencyCount+1)),
		dependencies:   make(map[int64][]store.Dependency, 2*(concurrentResolveDependencyCount+1)),
		dependencyStep: make(map[string]int, 2*concurrentResolveDependencyCount),
		steps:          make([]*concurrentResolveBarrier, concurrentResolveDependencyCount),
		rootArrived:    make(chan string, 2),
		releaseRoots:   make(chan struct{}),
	}

	var nextID int64 = 1
	for requestIndex := 0; requestIndex < 2; requestIndex++ {
		rootName := fmt.Sprintf("root-%d", requestIndex)
		root := &store.Artifact{ID: nextID, Name: rootName, Version: "1.0.0"}
		nextID++
		f.artifacts[rootName+"@1.0.0"] = root

		deps := make([]store.Dependency, 0, concurrentResolveDependencyCount)
		for step := 0; step < concurrentResolveDependencyCount; step++ {
			dependencyName := fmt.Sprintf("request-%d-dependency-%04d", requestIndex, step)
			artifact := &store.Artifact{ID: nextID, Name: dependencyName, Version: "1.0.0"}
			nextID++
			f.artifacts[dependencyName+"@1.0.0"] = artifact
			f.dependencyStep[dependencyName] = step
			deps = append(deps, store.Dependency{
				ArtifactID:     root.ID,
				DependencyName: dependencyName,
				DependencyVer:  "1.0.0",
			})
		}
		f.dependencies[root.ID] = deps
	}
	for step := range f.steps {
		f.steps[step] = newConcurrentResolveBarrier()
	}
	return f
}

func (f *concurrentResolveStore) GetByNameVersion(ctx context.Context, name, version string) (*store.Artifact, error) {
	f.getCalls.Add(1)
	if name == "root-0" || name == "root-1" {
		f.rootCalls.Add(1)
		select {
		case f.rootArrived <- name:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
		select {
		case <-f.releaseRoots:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	artifact, ok := f.artifacts[name+"@"+version]
	if !ok {
		return nil, store.ErrNotFound
	}
	return artifact, nil
}

func (f *concurrentResolveStore) ListDependencies(_ context.Context, artifactID int64) ([]store.Dependency, error) {
	f.listCalls.Add(1)
	return f.dependencies[artifactID], nil
}

func (f *concurrentResolveStore) GetDependency(ctx context.Context, name, version string) (*store.Artifact, error) {
	f.dependencyCalls.Add(1)
	step, ok := f.dependencyStep[name]
	if !ok {
		return nil, store.ErrNotFound
	}
	if err := f.steps[step].wait(ctx); err != nil {
		return nil, err
	}
	artifact, ok := f.artifacts[name+"@"+version]
	if !ok {
		return nil, store.ErrNotFound
	}
	return artifact, nil
}

func (f *concurrentResolveStore) ListVersions(_ context.Context, name string) ([]*store.Artifact, error) {
	artifact, ok := f.artifacts[name+"@1.0.0"]
	if !ok {
		return nil, store.ErrNotFound
	}
	return []*store.Artifact{artifact}, nil
}

type concurrentResolveResponse struct {
	status int
	body   []byte
}

func TestConcurrentResolveRequestsRemainIsolated(t *testing.T) {
	previousProcs := runtime.GOMAXPROCS(2)
	t.Cleanup(func() { runtime.GOMAXPROCS(previousProcs) })

	fixture := newConcurrentResolveStore()
	server := &Server{resolver: resolve.New(fixture)}
	responses := make([]concurrentResolveResponse, 2)

	requestCtx, cancelRequests := context.WithTimeout(context.Background(), 30*time.Second)
	t.Cleanup(cancelRequests)

	var requests sync.WaitGroup
	requests.Add(2)
	startRequest := func(index int) {
		go func() {
			defer requests.Done()
			payload := resolve.Request{Artifacts: []resolve.Target{{
				Name:    fmt.Sprintf("root-%d", index),
				Version: "1.0.0",
			}}}
			body, err := json.Marshal(payload)
			if err != nil {
				t.Errorf("marshal request %d: %v", index, err)
				return
			}
			req := httptest.NewRequest(http.MethodPost, "/resolve", bytes.NewReader(body)).WithContext(requestCtx)
			req.Header.Set("Content-Type", "application/json")
			recorder := httptest.NewRecorder()

			server.handleResolve(recorder, req)
			responses[index] = concurrentResolveResponse{status: recorder.Code, body: recorder.Body.Bytes()}
		}()
	}

	startRequest(0)
	waitForConcurrentResolveRoot(t, fixture.rootArrived, "root-0")
	startRequest(1)
	waitForConcurrentResolveRoot(t, fixture.rootArrived, "root-1")
	close(fixture.releaseRoots)

	finished := make(chan struct{})
	go func() {
		requests.Wait()
		close(finished)
	}()
	select {
	case <-finished:
	case <-time.After(30 * time.Second):
		t.Fatal("concurrent /resolve requests did not finish")
	}

	for index, response := range responses {
		if response.status != http.StatusOK {
			t.Fatalf("request %d status = %d, body = %s; want 200", index, response.status, response.body)
		}
		var order resolve.Order
		if err := json.Unmarshal(response.body, &order); err != nil {
			t.Fatalf("decode response %d: %v; body = %s", index, err, response.body)
		}
		if len(order.Order) != concurrentResolveDependencyCount+1 {
			t.Fatalf("request %d order length = %d, want %d", index, len(order.Order), concurrentResolveDependencyCount+1)
		}
		for step := 0; step < concurrentResolveDependencyCount; step++ {
			wantName := fmt.Sprintf("request-%d-dependency-%04d", index, step)
			if got := order.Order[step]; got.Name != wantName || got.Version != "1.0.0" {
				t.Fatalf("request %d order[%d] = %+v, want %s@1.0.0", index, step, got, wantName)
			}
		}
		wantRoot := fmt.Sprintf("root-%d", index)
		if got := order.Order[concurrentResolveDependencyCount]; got.Name != wantRoot || got.Version != "1.0.0" {
			t.Fatalf("request %d final order entry = %+v, want %s@1.0.0", index, got, wantRoot)
		}
	}

	if got := fixture.rootCalls.Load(); got != 2 {
		t.Errorf("root query calls = %d, want 2", got)
	}
	if got, want := fixture.dependencyCalls.Load(), int64(2*concurrentResolveDependencyCount); got != want {
		t.Errorf("dependency query calls = %d, want %d", got, want)
	}
	if got, want := fixture.getCalls.Load(), int64(2*(concurrentResolveDependencyCount+1)); got != want {
		t.Errorf("artifact query calls = %d, want %d", got, want)
	}
	if got, want := fixture.listCalls.Load(), int64(2*(concurrentResolveDependencyCount+1)); got != want {
		t.Errorf("dependency-list calls = %d, want %d", got, want)
	}
}

func waitForConcurrentResolveRoot(t *testing.T, arrived <-chan string, want string) {
	t.Helper()
	select {
	case got := <-arrived:
		if got != want {
			t.Fatalf("root query arrival = %q, want %q", got, want)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("timed out waiting for %s root query", want)
	}
}
