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

package state

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"k8s.io/apimachinery/pkg/util/wait"

	testhttp "sigs.k8s.io/ingress-controller-conformance/test/http"
)

// CheckBackend verifies that the response came from this scenario's backend.
func (s *Scenario) CheckBackend(req *testhttp.CapturedRequest, service string) error {
	if req.Namespace != s.Namespace || req.Ingress != s.IngressName || req.Service != service {
		return fmt.Errorf("expected backend %s/%s (Ingress %s), got namespace %q, Ingress %q, service %q",
			s.Namespace, service, s.IngressName, req.Namespace, req.Ingress, req.Service)
	}
	return nil
}

// WaitForBackend probes the route without changing the scenario's captured response.
func (s *Scenario) WaitForBackend(service, scheme, hostname, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return s.waitForBackend(ctx, service, scheme, hostname, path)
}

func (s *Scenario) waitForBackend(ctx context.Context, service, scheme, hostname, path string) error {
	// Ingress status and ready endpoints don't prove that the shared route
	// has been updated. Sample consecutive fresh connections.
	const requiredMatches = 3
	matches := 0
	lastMismatch := "no probe completed"
	err := wait.PollImmediateUntil(250*time.Millisecond, func() (bool, error) {
		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		req, res, err := testhttp.CaptureRoundTripContext(probeCtx, http.MethodGet, scheme, hostname, path, s.IPOrFQDN)
		if err == nil {
			err = s.CheckBackend(req, service)
			if err == nil && res.StatusCode == http.StatusOK {
				matches++
				return matches == requiredMatches, nil
			}
			if err != nil {
				err = fmt.Errorf("HTTP %d: %w", res.StatusCode, err)
			} else {
				err = fmt.Errorf("HTTP %d from the expected backend, want %d", res.StatusCode, http.StatusOK)
			}
		}
		matches = 0
		lastMismatch = err.Error()
		return false, nil
	}, ctx.Done())
	if err != nil {
		return fmt.Errorf("wait for backend %s/%s (Ingress %s) at %s, host %q, path %q: %w; last mismatch: %s",
			s.Namespace, service, s.IngressName, s.IPOrFQDN, hostname, path, err, lastMismatch)
	}
	return nil
}
