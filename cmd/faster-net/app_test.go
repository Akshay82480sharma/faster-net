package main

import (
	"errors"
	"io"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"faster-net/internal/nics"
)

func testHost(t *testing.T, elevate func() error) (*appHost, chan error, chan struct{}) {
	t.Helper()
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := ln.Addr().String()
	ln.Close()
	opened, done := make(chan struct{}, 9), make(chan error, 1)
	h := &appHost{addr: addr, saved: t.TempDir(), stop: make(chan os.Signal, 1), takeOver: 10 * time.Second, idle: time.Hour,
		opened: func() { opened <- struct{}{} }, elevate: elevate, nics: func() []nics.Nic { return nil }}
	return h, done, opened
}

func press(t *testing.T, addr string) (int, string) {
	t.Helper()
	resp, err := http.Post("http://"+addr+"/api/engine/elevate", "application/json", strings.NewReader("{}"))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	return resp.StatusCode, string(b)
}

func finished(t *testing.T, done chan error) {
	t.Helper()
	select {
	case err := <-done:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(20 * time.Second):
		t.Fatal("the app did not end")
	}
}

// The window opens before any question. A no leaves it open, and a yes hands the port over.
func TestAppAsksFromItsWindow(t *testing.T) {
	answer, asked := errors.New("cancelled"), 0
	var h *appHost
	second := make(chan net.Listener, 1)
	h, done, opened := testHost(t, func() error {
		asked++
		if answer == nil {
			go func() { // the copy with administrator rights, waiting for the port
				for {
					if ln, err := net.Listen("tcp4", h.addr); err == nil {
						second <- ln
						return
					}
					time.Sleep(20 * time.Millisecond)
				}
			}()
		}
		return answer
	})
	go func() { done <- h.run() }()
	<-opened
	if asked != 0 {
		t.Fatal("asked before the window was open")
	}
	if code, text := press(t, h.addr); code != http.StatusForbidden || !strings.Contains(text, "try again") {
		t.Fatalf("after No: %d %s", code, text)
	}
	if !answers(h.addr) {
		t.Fatal("the window lost its server after No")
	}
	answer = nil
	if code, _ := press(t, h.addr); code != http.StatusOK {
		t.Fatalf("after Yes: %d", code)
	}
	finished(t, done)
	(<-second).Close()
	if len(opened) != 0 {
		t.Fatal("a second window was opened")
	}
}

// If the other copy never comes up, the window must not stay dead.
func TestAppComesBackIfNobodyTakesOver(t *testing.T) {
	h, done, opened := testHost(t, func() error { return nil })
	h.takeOver = 500 * time.Millisecond
	go func() { done <- h.run() }()
	<-opened
	press(t, h.addr)
	time.Sleep(1500 * time.Millisecond)
	if !answers(h.addr) {
		t.Fatal("nobody serves the window")
	}
	h.stop <- os.Interrupt
	finished(t, done)
}

func TestAppEndsWhenItsWindowIsClosed(t *testing.T) {
	h, done, opened := testHost(t, nil)
	h.idle = 1800 * time.Millisecond
	go func() { done <- h.run() }()
	<-opened
	for range 5 { // an open window keeps asking
		time.Sleep(600 * time.Millisecond)
		resp, err := http.Get("http://" + h.addr + "/api/ping")
		if err != nil {
			t.Fatal("ended under an open window:", err)
		}
		resp.Body.Close()
	}
	finished(t, done)
}
