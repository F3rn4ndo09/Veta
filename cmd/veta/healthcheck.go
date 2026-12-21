package main

import (
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"time"
)

// runHealthcheck probes the local server's /healthz. It exists for the
// container HEALTHCHECK: the distroless image has no shell or curl. It reads
// only VETA_LISTEN_ADDR, so it works without the database or secrets.
func runHealthcheck(args []string) int {
	if len(args) != 0 {
		fmt.Fprintln(os.Stderr, "usage: veta healthcheck")
		return 2
	}
	url, err := healthcheckURL(os.Getenv("VETA_LISTEN_ADDR"))
	if err != nil {
		fmt.Fprintln(os.Stderr, "healthcheck:", err)
		return 1
	}
	return healthcheck(url, os.Stderr)
}

// healthcheckURL maps the listen address to a URL reachable from inside the
// container: wildcard or empty hosts become 127.0.0.1.
func healthcheckURL(listenAddr string) (string, error) {
	if listenAddr == "" {
		listenAddr = ":8080"
	}
	host, port, err := net.SplitHostPort(listenAddr)
	if err != nil {
		return "", fmt.Errorf("VETA_LISTEN_ADDR %q: %w", listenAddr, err)
	}
	if ip := net.ParseIP(host); host == "" || (ip != nil && ip.IsUnspecified()) {
		host = "127.0.0.1"
	}
	return "http://" + net.JoinHostPort(host, port) + "/healthz", nil
}

func healthcheck(url string, stderr io.Writer) int {
	client := &http.Client{Timeout: 3 * time.Second}
	resp, err := client.Get(url)
	if err != nil {
		fmt.Fprintln(stderr, "healthcheck:", err)
		return 1
	}
	defer resp.Body.Close()
	_, _ = io.Copy(io.Discard, resp.Body)
	if resp.StatusCode != http.StatusOK {
		fmt.Fprintln(stderr, "healthcheck: status", resp.StatusCode)
		return 1
	}
	return 0
}
