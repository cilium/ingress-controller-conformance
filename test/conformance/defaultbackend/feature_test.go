/*
Copyright 2020 The Kubernetes Authors.

Licensed under the Apache License, Version 2.0 (the "License");
you may not use this file except in compliance with the License.
You may obtain a copy of the License at

    http://www.apache.org/licenses/LICENSE-2.0

Unless required by applicable law or agreed to in writing, software
distributed under the License is distributed on an "AS IS" BASIS,
WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
See the License for the specific language governing permissions and
limitations under the License.
*/

package defaultbackend

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	tstate "sigs.k8s.io/ingress-controller-conformance/test/state"
)

func TestWaitForDefaultBackendRejectsStaleRoutes(t *testing.T) {
	const current = `{"namespace":"new","ingress":"default-backend","service":"echo-service"}`
	const previous = `{"namespace":"old","ingress":"load-balancing","service":"echo-service"}`
	var calls int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.Host != "my-host" || r.URL.Path != "/resource" {
			t.Errorf("unexpected probe: %s %s%s", r.Method, r.Host, r.URL.Path)
		}
		switch atomic.AddInt32(&calls, 1) {
		case 1, 4:
			fmt.Fprint(w, previous)
		case 2:
			http.Error(w, "no healthy upstream", http.StatusServiceUnavailable)
		default:
			fmt.Fprint(w, current)
		}
	}))
	defer server.Close()

	scenario := &tstate.Scenario{Namespace: "new", IngressName: "default-backend", IPOrFQDN: strings.TrimPrefix(server.URL, "http://")}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := waitForDefaultBackend(ctx, scenario, "echo-service", "my-host", "resource"); err != nil {
		t.Fatal(err)
	}
	if got := atomic.LoadInt32(&calls); got != 7 {
		t.Fatalf("probe succeeded after %d calls, want 7 (three consecutive matches)", got)
	}
	if scenario.CapturedRequest != nil || scenario.CapturedResponse != nil {
		t.Fatal("probe populated scenario assertions with its own response")
	}
}

func TestWaitForDefaultBackendDeadlineCancelsRequest(t *testing.T) {
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer server.Close()
	scenario := &tstate.Scenario{Namespace: "new", IngressName: "default-backend", IPOrFQDN: strings.TrimPrefix(server.URL, "http://")}
	ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel()
	start := time.Now()
	err := waitForDefaultBackend(ctx, scenario, "echo-service", "my-host", "/")
	if err == nil || !strings.Contains(err.Error(), "new/echo-service") {
		t.Fatalf("expected a timeout with backend identity, got %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("probe exceeded its deadline: %v", elapsed)
	}
}
