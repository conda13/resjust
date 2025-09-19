package main

import (
	"context"
	"encoding/csv"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"

	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	metrics "k8s.io/metrics/pkg/client/clientset/versioned"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/clientcmd"
	"k8s.io/client-go/util/homedir"
)

// Check if connection to Kubernetes API works
func checkK8sConnection(clientset *kubernetes.Clientset) error {
	_, err := clientset.CoreV1().Namespaces().List(context.TODO(), metav1.ListOptions{})
	if err != nil {
		return err
	}
	fmt.Println("✅ Connected to Kubernetes API successfully")
	return nil
}

// Get namespaces from environment variable
func getNamespaces(clientset *kubernetes.Clientset) ([]string, error) {
	nsEnv := os.Getenv("NAMESPACES")
	if nsEnv == "" {
		// No variable set → all namespaces
		fmt.Println("📂 No NAMESPACES provided, using ALL namespaces")
		return []string{""}, nil
	}

	// Specific namespaces
	names := strings.Split(nsEnv, ",")
	for i := range names {
		names[i] = strings.TrimSpace(names[i])
	}

	// Validate namespaces exist
	validNamespaces := []string{}
	for _, ns := range names {
		_, err := clientset.CoreV1().Namespaces().Get(context.TODO(), ns, metav1.GetOptions{})
		if err != nil {
			fmt.Printf("⚠️ Warning: namespace %s not found, skipping\n", ns)
			continue
		}
		validNamespaces = append(validNamespaces, ns)
	}

	if len(validNamespaces) == 0 {
		return nil, fmt.Errorf("no valid namespaces found")
	}

	fmt.Printf("📂 Monitoring namespaces: %v\n", validNamespaces)
	return validNamespaces, nil
}

func main() {
	// Use local kubeconfig
	kubeconfig := filepath.Join(homedir.HomeDir(), ".kube", "config")
	config, err := clientcmd.BuildConfigFromFlags("", kubeconfig)
	if err != nil {
		panic(err)
	}

	// Clients
	clientset, err := kubernetes.NewForConfig(config)
	if err != nil {
		panic(err)
	}
	metricsClient, err := metrics.NewForConfig(config)
	if err != nil {
		panic(err)
	}

	// Connection check
	if err := checkK8sConnection(clientset); err != nil {
		panic(fmt.Sprintf("❌ Failed to connect to Kubernetes API: %v", err))
	}

	// Get namespaces
	namespaces, err := getNamespaces(clientset)
	if err != nil {
		panic(err)
	}

	// CSV file -> append mode
	file, err := os.OpenFile("pod_usage.csv", os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0644)
	if err != nil {
		panic(err)
	}
	defer file.Close()
	writer := csv.NewWriter(file)
	defer writer.Flush()

	// Header only if file is empty
	fi, _ := file.Stat()
	if fi.Size() == 0 {
		writer.Write([]string{
			"timestamp", "namespace", "pod", "container",
			"cpu_millicores", "memory_bytes",
			"cpu_request_millicores", "memory_request_bytes",
			"cpu_limit_millicores", "memory_limit_bytes",
		})
		writer.Flush()
	}

	// Poll loop
	for {
		ts := time.Now().Format(time.RFC3339)

		for _, ns := range namespaces {
			// Get pod metrics
			podMetrics, err := metricsClient.MetricsV1beta1().PodMetricses(ns).List(context.TODO(), metav1.ListOptions{})
			if err != nil {
				fmt.Println("Error fetching metrics:", err)
				continue
			}

			// Get pods for requests/limits
			pods, err := clientset.CoreV1().Pods(ns).List(context.TODO(), metav1.ListOptions{})
			if err != nil {
				fmt.Println("Error fetching pods:", err)
				continue
			}

			// Map pod namespace -> container -> spec (numeric values)
			podMap := make(map[string]map[string]int64)
			for _, pod := range pods.Items {
				if _, ok := podMap[pod.Name]; !ok {
					podMap[pod.Name] = make(map[string]int64)
				}
				for _, c := range pod.Spec.Containers {
					podMap[pod.Name][c.Name+"-cpu_request"] = c.Resources.Requests.Cpu().MilliValue()
					podMap[pod.Name][c.Name+"-memory_request"] = c.Resources.Requests.Memory().Value()
					podMap[pod.Name][c.Name+"-cpu_limit"] = c.Resources.Limits.Cpu().MilliValue()
					podMap[pod.Name][c.Name+"-memory_limit"] = c.Resources.Limits.Memory().Value()
				}
			}

			// Write metrics
			for _, pod := range podMetrics.Items {
				for _, container := range pod.Containers {
					spec := podMap[pod.Name]
					cpu := container.Usage.Cpu().MilliValue()
					mem := container.Usage.Memory().Value()
					writer.Write([]string{
						ts,
						pod.Namespace,
						pod.Name,
						container.Name,
						fmt.Sprintf("%d", cpu),
						fmt.Sprintf("%d", mem),
						fmt.Sprintf("%d", spec[container.Name+"-cpu_request"]),
						fmt.Sprintf("%d", spec[container.Name+"-memory_request"]),
						fmt.Sprintf("%d", spec[container.Name+"-cpu_limit"]),
						fmt.Sprintf("%d", spec[container.Name+"-memory_limit"]),
					})
				}
			}
			writer.Flush()
		}

		time.Sleep(30 * time.Second)
	}
}
