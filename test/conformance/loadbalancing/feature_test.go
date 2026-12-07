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

package loadbalancing

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"k8s.io/apimachinery/pkg/util/sets"

	tstate "sigs.k8s.io/ingress-controller-conformance/test/state"
)

func TestLoadBalancingRejectsWrongBackendAfterProbe(t *testing.T) {
	var requests int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		namespace, ingress, pod := "new", "load-balancing", "probe-pod"
		switch atomic.AddInt32(&requests, 1) {
		case 1, 6:
			namespace, ingress, pod = "old", "default-backend", "old-pod"
		case 5:
			pod = "measured-pod"
		}
		fmt.Fprintf(w, `{"namespace":%q,"ingress":%q,"service":"echo-service","pod":%q}`, namespace, ingress, pod)
	}))
	defer server.Close()

	state = &tstate.Scenario{Namespace: "new", IngressName: "load-balancing", IPOrFQDN: strings.TrimPrefix(server.URL, "http://")}
	resultStatus = make(map[int]sets.String)
	err := iSendRequestsToUsingBackend(100, "http://load-balancing", "echo-service")
	if err == nil || !strings.Contains(err.Error(), `load-balancing request 2 (HTTP 200)`) || !strings.Contains(err.Error(), `namespace "old"`) {
		t.Fatalf("want a failure on the second measured request from the old backend, got %v", err)
	}
	if got := atomic.LoadInt32(&requests); got != 6 {
		t.Fatalf("made %d requests, want 4 probes and 2 measured requests", got)
	}
	if got := resultStatus[http.StatusOK]; !got.Equal(sets.NewString("measured-pod")) {
		t.Fatalf("counted %v, want only measured pods from the expected backend", got)
	}
}
