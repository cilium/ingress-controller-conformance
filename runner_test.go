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

package main

import (
	"errors"
	"io/ioutil"
	"path/filepath"
	"testing"

	"github.com/cucumber/godog"
)

func TestCleanupFailureStopsNextScenario(t *testing.T) {
	feature := filepath.Join(t.TempDir(), "cleanup.feature")
	if err := ioutil.WriteFile(feature, []byte(`Feature: Cleanup
  Scenario: successful scenario with failing cleanup
    Given a scenario is running
  Scenario: must not run
    Given a scenario is running
`), 0600); err != nil {
		t.Fatal(err)
	}

	deletionErr := errors.New("Ingress deletion timed out")
	initialized, executed := 0, 0
	err := testFeature(feature, func(ctx *godog.ScenarioContext, reportCleanupError func(error)) {
		initialized++
		ctx.Step(`^a scenario is running$`, func() error {
			executed++
			return nil
		})
		ctx.AfterScenario(func(_ *godog.Scenario, stepErr error) {
			if stepErr == nil {
				reportCleanupError(deletionErr)
			}
		})
	})
	var cleanupErr *scenarioCleanupError
	if !errors.As(err, &cleanupErr) || !errors.Is(err, deletionErr) {
		t.Fatalf("expected fatal cleanup error, got %v", err)
	}
	if initialized != 1 || executed != 1 {
		t.Fatalf("initialized %d and executed %d scenarios; want only the first", initialized, executed)
	}
}
