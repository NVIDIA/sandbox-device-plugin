package device_plugin

import (
	"io"
	"net/http"
	"strings"
	"testing"
	"testing/synctest"

	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/rest"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// The GFD retry loops must make all their configured attempts even after the
// delay between them has reached its cap.
func TestGFDRetriesAllSteps(t *testing.T) {
	tests := []struct {
		name string
		want int
		run  func(*kubernetes.Clientset) error
	}{
		{"WaitForKataRuntime", 50, func(c *kubernetes.Clientset) error {
			return WaitForKataRuntime(c, "node")
		}},
		{"LaunchPodWithRetries", 50, func(c *kubernetes.Clientset) error {
			return LaunchPodWithRetries(c, &corev1.Pod{}, "ns")
		}},
		{"CheckAndDeleteCompletedPod", 30, func(c *kubernetes.Clientset) error {
			return CheckAndDeleteCompletedPod(c, "gfd", "ns")
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			// synctest provides a fake clock, so the backoff delays are instant.
			synctest.Test(t, func(t *testing.T) {
				attempts := 0
				// Node and pod never become ready; pod creation always fails.
				transport := roundTripFunc(func(r *http.Request) (*http.Response, error) {
					status, body := http.StatusOK, "{}"
					switch {
					case r.Method == http.MethodPost:
						attempts++
						status = http.StatusForbidden
					case tt.name == "LaunchPodWithRetries":
						// no pre-existing pod
						status = http.StatusNotFound
					default:
						attempts++
					}
					return &http.Response{
						StatusCode: status,
						Header:     http.Header{"Content-Type": []string{"application/json"}},
						Body:       io.NopCloser(strings.NewReader(body)),
					}, nil
				})
				clientset, err := kubernetes.NewForConfig(&rest.Config{Host: "http://test", Transport: transport, QPS: -1})
				if err != nil {
					t.Fatal(err)
				}
				if err := tt.run(clientset); err == nil {
					t.Fatal("expected an error once retries are exhausted")
				}
				if attempts != tt.want {
					t.Errorf("got %d attempts, want %d", attempts, tt.want)
				}
			})
		})
	}
}
