package downloader

import (
	"mime"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"strings"
)

// The dashboard and the browser bridge listen on this computer only, but every web page the user opens
// can still send requests to 127.0.0.1. This file decides who may talk to them.

const maxRequestBody = 1 << 20

var extensionOriginRegex = regexp.MustCompile(`(?i)^(chrome|moz)-extension://[a-z0-9-]+$`)

type caller int

const (
	callerBlocked   caller = iota // a web page, or anything else in a browser that isn't ours
	callerLocal                   // the dashboard itself, or a program on this computer
	callerExtension               // a browser extension: may hand over downloads, nothing else
)

// identify tells who sent r. Browsers set Origin and Sec-Fetch-Site themselves; a page can't fake them.
// The Host header must have been checked first (see secure).
func identify(r *http.Request) caller {
	origin := r.Header.Get("Origin")
	if origin == "" {
		switch r.Header.Get("Sec-Fetch-Site") {
		case "", "none", "same-origin":
			return callerLocal
		}
		return callerBlocked
	}
	if origin == "http://"+r.Host {
		return callerLocal
	}
	if extensionOriginRegex.MatchString(origin) {
		return callerExtension
	}
	return callerBlocked
}

// secure wraps a whole local server. It only answers to its own address, so a site can't reach it by
// pointing its own name at 127.0.0.1 (DNS rebinding), and it can't be framed or run foreign scripts.
func secure(ln net.Listener, next http.Handler) http.Handler {
	port := ""
	if a, ok := ln.Addr().(*net.TCPAddr); ok {
		port = strconv.Itoa(a.Port)
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host, p, err := net.SplitHostPort(r.Host)
		if err != nil || p != port || (host != "127.0.0.1" && !strings.EqualFold(host, "localhost")) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		h := w.Header()
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("X-Frame-Options", "DENY")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self' 'unsafe-inline'; "+
			"img-src 'self' data:; font-src 'self'; connect-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
		next.ServeHTTP(w, r)
	})
}

// guard wraps one endpoint: only this method, only the dashboard and local programs, and browser
// extensions if forExtensions is set.
func guard(method string, forExtensions bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		who := identify(r)
		if who == callerBlocked || (who == callerExtension && !forExtensions) {
			http.Error(w, "forbidden", http.StatusForbidden)
			return
		}
		if who == callerExtension {
			h := w.Header()
			h.Set("Access-Control-Allow-Origin", r.Header.Get("Origin"))
			h.Set("Access-Control-Allow-Methods", method+", OPTIONS")
			h.Set("Access-Control-Allow-Headers", "Content-Type")
			h.Set("Vary", "Origin")
			if r.Method == http.MethodOptions {
				if r.Header.Get("Access-Control-Request-Private-Network") == "true" {
					h.Set("Access-Control-Allow-Private-Network", "true")
				}
				w.WriteHeader(http.StatusNoContent)
				return
			}
		}
		if r.Method != method {
			w.Header().Set("Allow", method)
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		if r.ContentLength != 0 {
			if mt, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); mt != "application/json" {
				http.Error(w, "send JSON", http.StatusUnsupportedMediaType)
				return
			}
			r.Body = http.MaxBytesReader(w, r.Body, maxRequestBody)
		}
		next(w, r)
	}
}
