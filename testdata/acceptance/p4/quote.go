// Standalone loopback fixture. Compiled by the test driver, not on the target.
package main

import (
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"time"
)

const current = "/srv/releases/quote/current"
const address = "127.0.0.1:8181"

type rates struct {
	Version string
	Price   int
}
type response struct {
	PID     int    `json:"pid"`
	Version string `json:"version"`
	Total   int    `json:"total,omitempty"`
}

func read(name string) (v rates, err error) {
	raw, err := os.ReadFile(name)
	if err != nil {
		return v, err
	}
	err = json.Unmarshal(raw, &v)
	return v, err
}
func handle(w http.ResponseWriter, r *http.Request) {
	if r.Method != "GET" || r.RequestURI != "/health" && r.RequestURI != "/quote?units=3" {
		http.NotFound(w, r)
		return
	}
	rate, err := read(current)
	if err != nil {
		http.Error(w, "unavailable", 503)
		return
	}
	result := response{PID: os.Getpid(), Version: rate.Version}
	host, _ := os.Hostname()
	w.Header().Set("Content-Type", "application/json")
	if host == "prod1" && rate.Version == "B" {
		w.WriteHeader(503)
	} else if r.RequestURI == "/quote?units=3" {
		result.Total = 3 * rate.Price
	}
	_ = json.NewEncoder(w).Encode(result)
}
func request(path string) (int, response, error) {
	var v response
	client := http.Client{Timeout: 3 * time.Second, Transport: &http.Transport{DisableKeepAlives: true}}
	resp, err := client.Get("http://" + address + path)
	if err != nil {
		return 0, v, err
	}
	defer resp.Body.Close()
	err = json.NewDecoder(resp.Body).Decode(&v)
	return resp.StatusCode, v, err
}
func run(action string) error {
	switch action {
	case "serve":
		server := http.Server{Addr: address, Handler: http.HandlerFunc(handle), ReadHeaderTimeout: 3 * time.Second}
		return server.ListenAndServe()
	case "validate":
		_, err := read("src/demo.txt")
		return err
	case current, "observe":
		sample, err := read(current)
		if err != nil {
			return err
		}
		health, live, err := request("/health")
		if err != nil {
			return err
		}
		if action == current {
			if health != 200 || live.Version != sample.Version {
				return errors.New("health")
			}
			return nil
		}
		link, err := os.Readlink(current)
		if err != nil {
			return err
		}
		status, v, err := request("/quote?units=3")
		if err != nil || live.PID != v.PID || live.Version != v.Version {
			return errors.New("inconsistent result")
		}
		return json.NewEncoder(os.Stdout).Encode(struct {
			response
			Health, Status int
			Disk, Slot     string
		}{v, health, status, sample.Version, link})
	}
	return errors.New("unknown action")
}
func main() {
	if len(os.Args) != 2 || run(os.Args[1]) != nil {
		os.Exit(1)
	}
}
