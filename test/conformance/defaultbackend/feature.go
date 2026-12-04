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
	"time"

	"github.com/cucumber/godog"
	"github.com/cucumber/messages-go/v10"
	"k8s.io/apimachinery/pkg/util/wait"

	testhttp "sigs.k8s.io/ingress-controller-conformance/test/http"
	"sigs.k8s.io/ingress-controller-conformance/test/kubernetes"
	tstate "sigs.k8s.io/ingress-controller-conformance/test/state"
)

var (
	state *tstate.Scenario
)

// IMPORTANT: Steps definitions are generated and should not be modified
// by hand but rather through make codegen. DO NOT EDIT.

// InitializeScenario configures the Feature to test
func InitializeScenario(ctx *godog.ScenarioContext) {
	ctx.Step(`^a new random namespace$`, aNewRandomNamespace)
	ctx.Step(`^an Ingress resource named "([^"]*)" with this spec:$`, anIngressResourceNamedWithThisSpec)
	ctx.Step(`^The Ingress status shows the IP address or FQDN where it is exposed$`, theIngressStatusShowsTheIPAddressOrFQDNWhereItIsExposed)
	ctx.Step(`^the default backend "([^"]*)" is reachable at http:\/\/"([^"]*)"\/"([^"]*)"$`, theDefaultBackendIsReachableAtHttp)
	ctx.Step(`^I send a "([^"]*)" request to http:\/\/"([^"]*)"\/"([^"]*)"$`, iSendARequestToHttp)
	ctx.Step(`^the response status-code must be (\d+)$`, theResponseStatuscodeMustBe)
	ctx.Step(`^the response must be served by the "([^"]*)" service$`, theResponseMustBeServedByTheService)
	ctx.Step(`^the response proto must be "([^"]*)"$`, theResponseProtoMustBe)
	ctx.Step(`^the response headers must contain <key> with matching <value>$`, theResponseHeadersMustContainKeyWithMatchingValue)
	ctx.Step(`^the request method must be "([^"]*)"$`, theRequestMethodMustBe)
	ctx.Step(`^the request path must be "([^"]*)"$`, theRequestPathMustBe)
	ctx.Step(`^the request proto must be "([^"]*)"$`, theRequestProtoMustBe)
	ctx.Step(`^the request headers must contain <key> with matching <value>$`, theRequestHeadersMustContainKeyWithMatchingValue)

	ctx.BeforeScenario(func(*godog.Scenario) {
		state = tstate.New()
	})

	ctx.AfterScenario(func(_ *messages.Pickle, err error) {
		state.Cleanup(err)
	})
}

func aNewRandomNamespace() error {
	ns, err := kubernetes.NewNamespace(kubernetes.KubeClient)
	if err != nil {
		return err
	}

	state.Namespace = ns
	return nil
}

func anIngressResourceNamedWithThisSpec(name string, spec *messages.PickleStepArgument_PickleDocString) error {
	ingress, err := kubernetes.IngressFromSpec(name, state.Namespace, spec.GetContent())
	if err != nil {
		return err
	}

	err = kubernetes.DeploymentsFromIngress(kubernetes.KubeClient, ingress)
	if err != nil {
		return err
	}

	err = kubernetes.NewIngress(kubernetes.KubeClient, state.Namespace, ingress)
	if err != nil {
		return err
	}

	state.IngressName = name

	return nil
}

func theIngressStatusShowsTheIPAddressOrFQDNWhereItIsExposed() error {
	ingress, err := kubernetes.WaitForIngressAddress(kubernetes.KubeClient, state.Namespace, state.IngressName)
	if err != nil {
		return err
	}

	state.IPOrFQDN = ingress
	return err
}

func iSendARequestToHttp(method string, hostname string, path string) error {
	return state.CaptureRoundTrip(method, "http", hostname, path)
}

func theResponseStatuscodeMustBe(statusCode int) error {
	return state.AssertStatusCode(statusCode)
}

func theResponseMustBeServedByTheService(service string) error {
	if err := state.AssertServedBy(service); err != nil {
		return err
	}
	req := state.CapturedRequest
	if req.Namespace != state.Namespace || req.Ingress != state.IngressName {
		return fmt.Errorf("expected service %q from Ingress %s/%s, but got %s/%s",
			service, state.Namespace, state.IngressName, req.Namespace, req.Ingress)
	}
	return nil
}

func theResponseProtoMustBe(proto string) error {
	return state.AssertResponseProto(proto)
}

func theResponseHeadersMustContainKeyWithMatchingValue(headers *messages.PickleStepArgument_PickleTable) error {
	return assertHeaderTable(headers, state.AssertResponseHeader)
}

func theRequestMethodMustBe(method string) error {
	return state.AssertMethod(method)
}

func theRequestPathMustBe(path string) error {
	return state.AssertRequestPath(path)
}

func theRequestProtoMustBe(proto string) error {
	return state.AssertRequestProto(proto)
}

func theRequestHeadersMustContainKeyWithMatchingValue(headers *messages.PickleStepArgument_PickleTable) error {
	return assertHeaderTable(headers, state.AssertRequestHeader)
}

func assertHeaderTable(headerTable *messages.PickleStepArgument_PickleTable, assertF func(key string, value string) error) error {
	if len(headerTable.Rows) < 1 {
		return fmt.Errorf("expected a table with at least one row")
	}

	for i, row := range headerTable.Rows {
		if len(row.Cells) != 2 {
			return fmt.Errorf("expected a table with 2 cells, it contained %v", len(row.Cells))
		}

		headerKey := row.Cells[0].Value
		headerValue := row.Cells[1].Value

		if i == 0 {
			if headerKey != "key" && headerValue != "value" {
				return fmt.Errorf("expected a table with a header row of 'key' and 'value' but got '%v' and '%v'", headerKey, headerValue)
			}
			// Skip the header row
			continue
		}

		if err := assertF(headerKey, headerValue); err != nil {
			return err
		}
	}

	return nil
}

func theDefaultBackendIsReachableAtHttp(service, hostname, path string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	return waitForDefaultBackend(ctx, state, service, hostname, path)
}

func waitForDefaultBackend(ctx context.Context, scenario *tstate.Scenario, service, hostname, path string) error {
	// Neither Ingress status nor ready endpoints prove the shared route was
	// updated. Sample fresh connections so that one updated proxy isn't enough
	// when a subsequent probe still hits the previous scenario's catch-all.
	const requiredMatches = 3
	matches := 0
	lastMismatch := "no probe completed"
	err := wait.PollImmediateUntil(250*time.Millisecond, func() (bool, error) {
		probeCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
		defer cancel()
		req, res, err := testhttp.CaptureRoundTripContext(probeCtx, http.MethodGet, "http", hostname, path, scenario.IPOrFQDN)
		switch {
		case err != nil:
			lastMismatch = err.Error()
		case res.StatusCode == http.StatusOK && req.Namespace == scenario.Namespace && req.Ingress == scenario.IngressName && req.Service == service:
			matches++
			return matches == requiredMatches, nil
		default:
			lastMismatch = fmt.Sprintf("HTTP %d from namespace %q, Ingress %q, service %q", res.StatusCode, req.Namespace, req.Ingress, req.Service)
		}
		matches = 0
		return false, nil
	}, ctx.Done())
	if err != nil {
		return fmt.Errorf("wait for default backend %s/%s (Ingress %s) at %s, host %q, path %q: %w; last mismatch: %s",
			scenario.Namespace, service, scenario.IngressName, scenario.IPOrFQDN, hostname, path, err, lastMismatch)
	}
	return nil
}
