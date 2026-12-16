// Copyright 2025 Google LLC
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package k8s

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/GoogleCloudPlatform/gke-mcp/pkg/config"
	"github.com/GoogleCloudPlatform/gke-mcp/pkg/tools/params"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
	metricsfake "k8s.io/metrics/pkg/client/clientset/versioned/fake"
)

func TestGetK8SPodMetrics(t *testing.T) {
	ctx := context.Background()
	cluster := params.Cluster{
		ProjectID:   "test-project",
		Location:    "us-central1",
		ClusterName: "test-cluster",
	}

	pod1 := &metricsv1beta1.PodMetrics{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "web-pod-1",
			Namespace: "default",
			Labels: map[string]string{
				"app": "web",
			},
		},
		Containers: []metricsv1beta1.ContainerMetrics{
			{
				Name: "app",
				Usage: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("150m"),
					corev1.ResourceMemory: resource.MustParse("256Mi"),
				},
			},
			{
				Name: "sidecar",
				Usage: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("50m"),
					corev1.ResourceMemory: resource.MustParse("128Mi"),
				},
			},
		},
	}

	pod2 := &metricsv1beta1.PodMetrics{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "db-pod-1",
			Namespace: "prod",
		},
		Containers: []metricsv1beta1.ContainerMetrics{
			{
				Name: "postgres",
				Usage: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("500m"),
					corev1.ResourceMemory: resource.MustParse("1024Mi"),
				},
			},
		},
	}

	tests := []struct {
		name            string
		args            *getK8SPodMetricsArgs
		objects         []runtime.Object
		providerErr     error
		wantErr         bool
		wantContains    []string
		wantNotContains []string
	}{
		{
			name: "single pod metrics aggregates containers",
			args: &getK8SPodMetricsArgs{
				Cluster:   cluster,
				Namespace: "default",
				Name:      "web-pod-1",
			},
			objects:      []runtime.Object{pod1, pod2},
			wantContains: []string{"NAME", "CPU(cores)", "MEMORY(bytes)", "web-pod-1", "200m", "384Mi"},
		},
		{
			name: "default namespace list when namespace omitted",
			args: &getK8SPodMetricsArgs{
				Cluster: cluster,
			},
			objects:         []runtime.Object{pod1, pod2},
			wantContains:    []string{"web-pod-1", "200m", "384Mi"},
			wantNotContains: []string{"db-pod-1"},
		},
		{
			name: "all namespaces list includes NAMESPACE column",
			args: &getK8SPodMetricsArgs{
				Cluster:       cluster,
				AllNamespaces: true,
			},
			objects:      []runtime.Object{pod1, pod2},
			wantContains: []string{"NAMESPACE", "default", "web-pod-1", "prod", "db-pod-1", "500m", "1024Mi"},
		},
		{
			name: "label selector list filters pods",
			args: &getK8SPodMetricsArgs{
				Cluster:       cluster,
				Namespace:     "default",
				LabelSelector: "app=web",
			},
			objects:      []runtime.Object{pod1},
			wantContains: []string{"web-pod-1", "200m", "384Mi"},
		},
		{
			name: "no pod metrics found",
			args: &getK8SPodMetricsArgs{
				Cluster:   cluster,
				Namespace: "empty-ns",
			},
			objects:      []runtime.Object{pod1},
			wantContains: []string{"No pod metrics found."},
		},
		{
			name: "pod not found returns tool error",
			args: &getK8SPodMetricsArgs{
				Cluster:   cluster,
				Namespace: "default",
				Name:      "missing-pod",
			},
			objects:      []runtime.Object{pod1},
			wantErr:      true,
			wantContains: []string{"failed to get pod metrics"},
		},
		{
			name: "both name and allNamespaces rejected",
			args: &getK8SPodMetricsArgs{
				Cluster:       cluster,
				Name:          "web-pod-1",
				AllNamespaces: true,
			},
			wantErr:      true,
			wantContains: []string{"cannot specify both name and allNamespaces"},
		},
		{
			name: "both name and labelSelector rejected",
			args: &getK8SPodMetricsArgs{
				Cluster:       cluster,
				Namespace:     "default",
				Name:          "web-pod-1",
				LabelSelector: "app=web",
			},
			wantErr:      true,
			wantContains: []string{"cannot specify both name and labelSelector"},
		},
		{
			name: "provider error returns tool error",
			args: &getK8SPodMetricsArgs{
				Cluster: cluster,
			},
			providerErr:  errors.New("unreachable cluster"),
			wantErr:      true,
			wantContains: []string{"failed to get metrics client"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeClient := metricsfake.NewSimpleClientset()
			var storedPods []metricsv1beta1.PodMetrics
			for _, obj := range tt.objects {
				if pm, ok := obj.(*metricsv1beta1.PodMetrics); ok {
					storedPods = append(storedPods, *pm)
				}
			}
			fakeClient.PrependReactor("get", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
				ga := action.(k8stesting.GetAction)
				for i := range storedPods {
					if storedPods[i].Namespace == ga.GetNamespace() && storedPods[i].Name == ga.GetName() {
						return true, &storedPods[i], nil
					}
				}
				return true, nil, errors.New("not found")
			})
			fakeClient.PrependReactor("list", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
				la := action.(k8stesting.ListAction)
				list := &metricsv1beta1.PodMetricsList{}
				for _, pm := range storedPods {
					if la.GetNamespace() == "" || pm.Namespace == la.GetNamespace() {
						list.Items = append(list.Items, pm)
					}
				}
				return true, list, nil
			})

			h := &handlers{
				c: &config.Config{},
				provider: &mockClientProvider{
					metricsClient: fakeClient,
					err:           tt.providerErr,
				},
			}

			res, _, err := h.getK8SPodMetrics(ctx, &mcp.CallToolRequest{}, tt.args)
			if err != nil {
				t.Fatalf("unexpected protocol error: %v", err)
			}
			if res.IsError != tt.wantErr {
				t.Fatalf("IsError = %v, want %v (content: %+v)", res.IsError, tt.wantErr, res.Content)
			}
			text := res.Content[0].(*mcp.TextContent).Text
			for _, s := range tt.wantContains {
				if !strings.Contains(text, s) {
					t.Errorf("output %q missing expected substring %q", text, s)
				}
			}
			for _, s := range tt.wantNotContains {
				if strings.Contains(text, s) {
					t.Errorf("output %q unexpectedly contained %q", text, s)
				}
			}
		})
	}
}

func TestGetK8SNodeMetrics(t *testing.T) {
	ctx := context.Background()
	cluster := params.Cluster{
		ProjectID:   "test-project",
		Location:    "us-central1",
		ClusterName: "test-cluster",
	}

	node1 := &metricsv1beta1.NodeMetrics{
		ObjectMeta: metav1.ObjectMeta{
			Name: "gke-node-1",
			Labels: map[string]string{
				"cloud.google.com/gke-nodepool": "pool-a",
			},
		},
		Usage: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("850m"),
			corev1.ResourceMemory: resource.MustParse("2048Mi"),
		},
	}
	node2 := &metricsv1beta1.NodeMetrics{
		ObjectMeta: metav1.ObjectMeta{Name: "gke-node-2"},
		Usage: corev1.ResourceList{
			corev1.ResourceCPU:    resource.MustParse("1200m"),
			corev1.ResourceMemory: resource.MustParse("4096Mi"),
		},
	}

	tests := []struct {
		name         string
		args         *getK8SNodeMetricsArgs
		objects      []runtime.Object
		injectErr    bool
		wantErr      bool
		wantContains []string
	}{
		{
			name: "single node metrics",
			args: &getK8SNodeMetricsArgs{
				Cluster: cluster,
				Name:    "gke-node-1",
			},
			objects:      []runtime.Object{node1, node2},
			wantContains: []string{"NAME", "CPU(cores)", "MEMORY(bytes)", "gke-node-1", "850m", "2048Mi"},
		},
		{
			name: "cluster-wide node metrics list",
			args: &getK8SNodeMetricsArgs{
				Cluster: cluster,
			},
			objects:      []runtime.Object{node1, node2},
			wantContains: []string{"gke-node-1", "850m", "2048Mi", "gke-node-2", "1200m", "4096Mi"},
		},
		{
			name: "label selector list filters nodes",
			args: &getK8SNodeMetricsArgs{
				Cluster:       cluster,
				LabelSelector: "cloud.google.com/gke-nodepool=pool-a",
			},
			objects:      []runtime.Object{node1},
			wantContains: []string{"gke-node-1", "850m"},
		},
		{
			name: "no node metrics found",
			args: &getK8SNodeMetricsArgs{
				Cluster: cluster,
			},
			objects:      nil,
			wantContains: []string{"No node metrics found."},
		},
		{
			name: "both name and labelSelector rejected",
			args: &getK8SNodeMetricsArgs{
				Cluster:       cluster,
				Name:          "gke-node-1",
				LabelSelector: "cloud.google.com/gke-nodepool=pool-a",
			},
			wantErr:      true,
			wantContains: []string{"cannot specify both name and labelSelector"},
		},
		{
			name: "node not found returns tool error",
			args: &getK8SNodeMetricsArgs{
				Cluster: cluster,
				Name:    "missing-node",
			},
			objects:      []runtime.Object{node1},
			wantErr:      true,
			wantContains: []string{"failed to get node metrics"},
		},
		{
			name: "metrics server error returns tool error",
			args: &getK8SNodeMetricsArgs{
				Cluster: cluster,
			},
			injectErr:    true,
			wantErr:      true,
			wantContains: []string{"failed to list node metrics"},
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fakeClient := metricsfake.NewSimpleClientset()
			var storedNodes []metricsv1beta1.NodeMetrics
			for _, obj := range tt.objects {
				if nm, ok := obj.(*metricsv1beta1.NodeMetrics); ok {
					storedNodes = append(storedNodes, *nm)
				}
			}
			fakeClient.PrependReactor("get", "nodes", func(action k8stesting.Action) (bool, runtime.Object, error) {
				ga := action.(k8stesting.GetAction)
				for i := range storedNodes {
					if storedNodes[i].Name == ga.GetName() {
						return true, &storedNodes[i], nil
					}
				}
				return true, nil, errors.New("not found")
			})
			fakeClient.PrependReactor("list", "nodes", func(_ k8stesting.Action) (bool, runtime.Object, error) {
				return true, &metricsv1beta1.NodeMetricsList{Items: storedNodes}, nil
			})
			if tt.injectErr {
				fakeClient.PrependReactor("list", "nodes", func(_ k8stesting.Action) (bool, runtime.Object, error) {
					return true, nil, errors.New("metrics API unavailable")
				})
			}

			h := &handlers{
				c: &config.Config{},
				provider: &mockClientProvider{
					metricsClient: fakeClient,
				},
			}

			res, _, err := h.getK8SNodeMetrics(ctx, &mcp.CallToolRequest{}, tt.args)
			if err != nil {
				t.Fatalf("unexpected protocol error: %v", err)
			}
			if res.IsError != tt.wantErr {
				t.Fatalf("IsError = %v, want %v", res.IsError, tt.wantErr)
			}
			text := res.Content[0].(*mcp.TextContent).Text
			for _, s := range tt.wantContains {
				if !strings.Contains(text, s) {
					t.Errorf("output %q missing expected substring %q", text, s)
				}
			}
		})
	}
}
