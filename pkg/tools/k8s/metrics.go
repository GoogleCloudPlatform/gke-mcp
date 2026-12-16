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
	"bytes"
	"context"
	"fmt"
	"text/tabwriter"

	"github.com/GoogleCloudPlatform/gke-mcp/pkg/tools/params"
	"github.com/modelcontextprotocol/go-sdk/mcp"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	metricsv1beta1 "k8s.io/metrics/pkg/apis/metrics/v1beta1"
)

type getK8SPodMetricsArgs struct {
	params.Cluster
	Name          string `json:"name,omitempty" jsonschema:"Optional. The name of a specific pod to retrieve metrics for."`
	Namespace     string `json:"namespace,omitempty" jsonschema:"Optional. The namespace of the pods. If not specified and allNamespaces is false, 'default' is used."`
	AllNamespaces bool   `json:"allNamespaces,omitempty" jsonschema:"Optional. If true, retrieve pod metrics across all namespaces."`
	LabelSelector string `json:"labelSelector,omitempty" jsonschema:"Optional. A label selector to filter pods (e.g., 'app=nginx')."`
}

type getK8SNodeMetricsArgs struct {
	params.Cluster
	Name          string `json:"name,omitempty" jsonschema:"Optional. The name of a specific node to retrieve metrics for. If empty, metrics for all nodes are returned."`
	LabelSelector string `json:"labelSelector,omitempty" jsonschema:"Optional. A label selector to filter nodes."`
}

func (h *handlers) getK8SPodMetrics(ctx context.Context, _ *mcp.CallToolRequest, args *getK8SPodMetricsArgs) (*mcp.CallToolResult, any, error) {
	if args == nil {
		return params.ErrorResult(fmt.Errorf("arguments cannot be nil")), nil, nil
	}

	if args.Name != "" && args.LabelSelector != "" {
		return params.ErrorResult(fmt.Errorf("cannot specify both name and labelSelector")), nil, nil
	}

	metricsClient, err := h.provider.MetricsClient(ctx, args.ClusterPath())
	if err != nil {
		return params.ErrorResult(fmt.Errorf("failed to get metrics client: %w", err)), nil, nil
	}

	namespace := args.Namespace
	if args.AllNamespaces {
		namespace = metav1.NamespaceAll
	} else if namespace == "" {
		namespace = metav1.NamespaceDefault
	}

	var items []metricsv1beta1.PodMetrics
	if args.Name != "" {
		if args.AllNamespaces {
			return params.ErrorResult(fmt.Errorf("cannot specify both name and allNamespaces")), nil, nil
		}
		podMetrics, err := metricsClient.MetricsV1beta1().PodMetricses(namespace).Get(ctx, args.Name, metav1.GetOptions{})
		if err != nil {
			return params.ErrorResult(fmt.Errorf("failed to get pod metrics: %w", err)), nil, nil
		}
		items = []metricsv1beta1.PodMetrics{*podMetrics}
	} else {
		list, err := metricsClient.MetricsV1beta1().PodMetricses(namespace).List(ctx, metav1.ListOptions{
			LabelSelector: args.LabelSelector,
		})
		if err != nil {
			return params.ErrorResult(fmt.Errorf("failed to list pod metrics: %w", err)), nil, nil
		}
		items = list.Items
	}

	if len(items) == 0 {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: "No pod metrics found."},
			},
		}, nil, nil
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: formatPodMetricsTable(items, args.AllNamespaces)},
		},
	}, nil, nil
}

func (h *handlers) getK8SNodeMetrics(ctx context.Context, _ *mcp.CallToolRequest, args *getK8SNodeMetricsArgs) (*mcp.CallToolResult, any, error) {
	if args == nil {
		return params.ErrorResult(fmt.Errorf("arguments cannot be nil")), nil, nil
	}

	if args.Name != "" && args.LabelSelector != "" {
		return params.ErrorResult(fmt.Errorf("cannot specify both name and labelSelector")), nil, nil
	}

	metricsClient, err := h.provider.MetricsClient(ctx, args.ClusterPath())
	if err != nil {
		return params.ErrorResult(fmt.Errorf("failed to get metrics client: %w", err)), nil, nil
	}

	var items []metricsv1beta1.NodeMetrics
	if args.Name != "" {
		nodeMetrics, err := metricsClient.MetricsV1beta1().NodeMetricses().Get(ctx, args.Name, metav1.GetOptions{})
		if err != nil {
			return params.ErrorResult(fmt.Errorf("failed to get node metrics: %w", err)), nil, nil
		}
		items = []metricsv1beta1.NodeMetrics{*nodeMetrics}
	} else {
		list, err := metricsClient.MetricsV1beta1().NodeMetricses().List(ctx, metav1.ListOptions{
			LabelSelector: args.LabelSelector,
		})
		if err != nil {
			return params.ErrorResult(fmt.Errorf("failed to list node metrics: %w", err)), nil, nil
		}
		items = list.Items
	}

	if len(items) == 0 {
		return &mcp.CallToolResult{
			Content: []mcp.Content{
				&mcp.TextContent{Text: "No node metrics found."},
			},
		}, nil, nil
	}

	return &mcp.CallToolResult{
		Content: []mcp.Content{
			&mcp.TextContent{Text: formatNodeMetricsTable(items)},
		},
	}, nil, nil
}

func formatPodMetricsTable(items []metricsv1beta1.PodMetrics, showNamespace bool) string {
	var buf bytes.Buffer
	w := tabwriter.NewWriter(&buf, 0, 0, 3, ' ', 0)
	if showNamespace {
		_, _ = fmt.Fprintln(w, "NAMESPACE\tNAME\tCPU(cores)\tMEMORY(bytes)")
	} else {
		_, _ = fmt.Fprintln(w, "NAME\tCPU(cores)\tMEMORY(bytes)")
	}

	for _, pm := range items {
		var cpuTotal, memTotal resource.Quantity
		for _, c := range pm.Containers {
			if cpu, ok := c.Usage[corev1.ResourceCPU]; ok {
				cpuTotal.Add(cpu)
			}
			if mem, ok := c.Usage[corev1.ResourceMemory]; ok {
				memTotal.Add(mem)
			}
		}
		cpuStr := fmt.Sprintf("%dm", cpuTotal.MilliValue())
		memStr := fmt.Sprintf("%dMi", memTotal.Value()/(1024*1024))
		if showNamespace {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\t%s\n", pm.Namespace, pm.Name, cpuStr, memStr)
		} else {
			_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", pm.Name, cpuStr, memStr)
		}
	}
	_ = w.Flush()
	return buf.String()
}

func formatNodeMetricsTable(items []metricsv1beta1.NodeMetrics) string {
	var buf bytes.Buffer
	w := tabwriter.NewWriter(&buf, 0, 0, 3, ' ', 0)
	_, _ = fmt.Fprintln(w, "NAME\tCPU(cores)\tMEMORY(bytes)")

	for _, nm := range items {
		cpu := nm.Usage[corev1.ResourceCPU]
		mem := nm.Usage[corev1.ResourceMemory]
		cpuStr := fmt.Sprintf("%dm", cpu.MilliValue())
		memStr := fmt.Sprintf("%dMi", mem.Value()/(1024*1024))
		_, _ = fmt.Fprintf(w, "%s\t%s\t%s\n", nm.Name, cpuStr, memStr)
	}
	_ = w.Flush()
	return buf.String()
}
