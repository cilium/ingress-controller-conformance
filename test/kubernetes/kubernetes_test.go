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

package kubernetes

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	networking "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/kubernetes/fake"
	ktesting "k8s.io/client-go/testing"
)

func TestCleanupScenarioWaitsForIngressDeletion(t *testing.T) {
	ingress := &networking.Ingress{ObjectMeta: metav1.ObjectMeta{Namespace: "scenario", Name: "old"}}
	client := fake.NewSimpleClientset(ingress)
	// The DELETE succeeds immediately but the Ingress is still visible on the first GET.
	gets := 0
	client.PrependReactor("get", "ingresses", func(action ktesting.Action) (bool, runtime.Object, error) {
		gets++
		return gets == 1, ingress, nil
	})

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := CleanupScenario(ctx, client, ingress.Namespace, ingress.Name); err != nil {
		t.Fatal(err)
	}
	var actions []string
	for _, action := range client.Actions() {
		actions = append(actions, action.GetVerb()+" "+action.GetResource().Resource)
	}
	want := []string{"delete ingresses", "get ingresses", "get ingresses", "delete namespaces"}
	if !reflect.DeepEqual(actions, want) {
		t.Fatalf("cleanup actions = %v, want %v", actions, want)
	}
}

func TestCleanupScenarioKeepsNamespaceOnIngressFailure(t *testing.T) {
	deleteErr := errors.New("cannot delete Ingress")
	for _, tc := range []struct {
		name    string
		timeout time.Duration
		failure error
		wantErr error
	}{
		{name: "delete fails", timeout: 5 * time.Second, failure: deleteErr, wantErr: deleteErr},
		{name: "deletion times out", timeout: 100 * time.Millisecond, wantErr: wait.ErrWaitTimeout},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ingress := &networking.Ingress{ObjectMeta: metav1.ObjectMeta{Namespace: "scenario", Name: "old"}}
			client := fake.NewSimpleClientset(ingress)
			// Do not remove the object: the delete either fails or never completes.
			client.PrependReactor("delete", "ingresses", func(ktesting.Action) (bool, runtime.Object, error) {
				return true, nil, tc.failure
			})
			ctx, cancel := context.WithTimeout(context.Background(), tc.timeout)
			defer cancel()
			if err := CleanupScenario(ctx, client, ingress.Namespace, ingress.Name); !errors.Is(err, tc.wantErr) {
				t.Fatalf("cleanup returned %v, want %v", err, tc.wantErr)
			}
			for _, action := range client.Actions() {
				if action.Matches("delete", "namespaces") {
					t.Fatal("namespace was deleted before the Ingress was gone")
				}
			}
		})
	}
}
