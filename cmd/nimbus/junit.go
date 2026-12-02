package main

import (
	"encoding/json"
	"encoding/xml"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"time"

	"github.com/nimbus-all-cloud/emulator/pkg/db"
)

// JUnit XML report shapes (testsuite "nimbus-run", one testcase per recorded
// request), written so CI gets evidence even for non-Go test commands.
type junitTestSuite struct {
	XMLName  xml.Name        `xml:"testsuite"`
	Name     string          `xml:"name,attr"`
	Tests    int             `xml:"tests,attr"`
	Failures int             `xml:"failures,attr"`
	Time     string          `xml:"time,attr"`
	Cases    []junitTestCase `xml:"testcase"`
}

type junitTestCase struct {
	Name      string        `xml:"name,attr"`
	Classname string        `xml:"classname,attr"`
	Time      string        `xml:"time,attr"`
	Failure   *junitFailure `xml:"failure,omitempty"`
}

type junitFailure struct {
	Message string `xml:"message,attr"`
	Body    string `xml:",chardata"`
}

// fetchRequests reads the request-inspector log (GET /api/v1/requests) from a
// running instance, oldest first.
func fetchRequests(endpoint string) ([]db.RequestEntry, error) {
	return fetchRequestsForSession(endpoint, "")
}

func fetchRequestsForSession(endpoint, sessionID string) ([]db.RequestEntry, error) {
	client := &http.Client{Timeout: 10 * time.Second}
	query := url.Values{"limit": []string{"100000"}}
	if sessionID != "" {
		query.Set("session_id", sessionID)
	}
	resp, err := client.Get(endpoint + "/api/v1/requests?" + query.Encode())
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GET /api/v1/requests: %s", resp.Status)
	}
	var body struct {
		Requests []db.RequestEntry `json:"requests"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		return nil, err
	}
	// The inspector returns newest first; flip to chronological.
	slices.Reverse(body.Requests)
	return body.Requests, nil
}

// junitForRequests builds the report: testcase name "METHOD path", classname
// "<provider>.<service>", failure when status >= 400.
func junitForRequests(requests []db.RequestEntry) junitTestSuite {
	suite := junitTestSuite{Name: "nimbus-run", Tests: len(requests)}
	var total time.Duration
	for _, r := range requests {
		d := time.Duration(r.LatencyMs) * time.Millisecond
		total += d
		tc := junitTestCase{
			Name:      r.Method + " " + r.Path,
			Classname: r.Provider + "." + r.Service,
			Time:      fmt.Sprintf("%.3f", d.Seconds()),
		}
		if r.Status >= 400 {
			suite.Failures++
			tc.Failure = &junitFailure{
				Message: fmt.Sprintf("HTTP %d", r.Status),
				Body:    r.ResponseBody,
			}
		}
		suite.Cases = append(suite.Cases, tc)
	}
	suite.Time = fmt.Sprintf("%.3f", total.Seconds())
	return suite
}

// writeJUnitFromRequests fetches the request log from the instance at
// endpoint and writes it as JUnit XML to path.
func writeJUnitFromRequests(endpoint, path string) error {
	requests, err := fetchRequests(endpoint)
	if err != nil {
		return err
	}
	return writeJUnit(path, junitForRequests(requests))
}

func writeJUnitFromSession(endpoint, path, sessionID string) error {
	requests, err := fetchRequestsForSession(endpoint, sessionID)
	if err != nil {
		return err
	}
	return writeJUnit(path, junitForRequests(requests))
}

func writeJUnit(path string, suite junitTestSuite) error {
	if dir := filepath.Dir(path); dir != "." && dir != "" {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			return err
		}
	}
	out, err := xml.MarshalIndent(suite, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append([]byte(xml.Header), append(out, '\n')...), 0o644)
}
