/* Copyright 2026 Dnote Authors
 *
 * Licensed under the Apache License, Version 2.0 (the "License");
 * you may not use this file except in compliance with the License.
 * You may obtain a copy of the License at
 *
 *     http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing, software
 * distributed under the License is distributed on an "AS IS" BASIS,
 * WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
 * See the License for the specific language governing permissions and
 * limitations under the License.
 */

package cmd

import (
	"io"
	"net"
	"net/http"
	"syscall"
	"testing"
	"time"

	"github.com/dnote/dnote/pkg/assert"
)

func TestServeFinishesRequestsOnSIGTERM(t *testing.T) {
	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()

	started := make(chan struct{})
	srv := &http.Server{
		Addr: addr,
		Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			close(started)
			time.Sleep(300 * time.Millisecond)
			w.Write([]byte("done"))
		}),
	}

	serveErr := make(chan error, 1)
	go func() {
		serveErr <- serve(srv, 5*time.Second)
	}()

	// Wait for the server to accept connections
	var res *http.Response
	resCh := make(chan *http.Response, 1)
	reqErr := make(chan error, 1)
	go func() {
		for range 50 {
			r, err := http.Get("http://" + addr)
			if err == nil {
				resCh <- r
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		reqErr <- err
	}()

	select {
	case <-started:
	case err := <-reqErr:
		t.Fatal(err)
	case <-time.After(5 * time.Second):
		t.Fatal("request did not start")
	}

	if err := syscall.Kill(syscall.Getpid(), syscall.SIGTERM); err != nil {
		t.Fatal(err)
	}

	select {
	case res = <-resCh:
	case <-time.After(5 * time.Second):
		t.Fatal("in-flight request did not finish")
	}
	body, _ := io.ReadAll(res.Body)
	res.Body.Close()
	assert.Equal(t, string(body), "done", "response body mismatch")

	select {
	case err := <-serveErr:
		assert.Equal(t, err, nil, "serve error")
	case <-time.After(5 * time.Second):
		t.Fatal("serve did not return")
	}
}
