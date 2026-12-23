package auth

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoginLimiterWindowAndSuccess(t *testing.T) {
	now := time.Unix(0, 0)
	l := NewLoginLimiter()
	l.now = func() time.Time { return now }

	for i := 0; i < loginMaxPerClient-1; i++ {
		l.Reserve("a")
	}
	if _, ok := l.Reserve("a"); !ok {
		t.Fatal("the last allowed attempt was refused")
	}
	l.Succeeded("a")
	for i := 0; i < loginMaxPerClient; i++ {
		if _, ok := l.Reserve("a"); !ok {
			t.Fatalf("attempt %d after a successful login was refused", i+1)
		}
	}
	now = now.Add(5 * time.Minute)
	if wait, ok := l.Reserve("a"); ok || wait != 10*time.Minute {
		t.Fatalf("wait = %v, ok = %v; want 10m, false", wait, ok)
	}
	now = now.Add(10 * time.Minute)
	if _, ok := l.Reserve("a"); !ok {
		t.Error("still refused after the window ended")
	}
	if len(l.clients) != 1 {
		t.Errorf("%d clients kept, want 1", len(l.clients))
	}
}

func TestLoginLimiterTotalIsNotSpentByRefusedClients(t *testing.T) {
	l := NewLoginLimiter()
	for i := 0; i < 1000; i++ {
		l.Reserve("one noisy client")
	}
	if _, ok := l.Reserve("someone else"); !ok {
		t.Error("one client used up the total for everyone")
	}
}

func TestLoginLimiterParallel(t *testing.T) {
	l := NewLoginLimiter()
	var wg sync.WaitGroup
	var allowed atomic.Int32
	for i := 0; i < 500; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, ok := l.Reserve(fmt.Sprint(i)); ok {
				allowed.Add(1)
			}
		}()
	}
	wg.Wait()
	if allowed.Load() != loginMaxTotal {
		t.Errorf("%d attempts allowed, want %d", allowed.Load(), loginMaxTotal)
	}
}

func TestClientKey(t *testing.T) {
	for _, c := range []struct{ name, remote, xff, want string }{
		{"proxy appended the real peer", "172.18.0.2:5000", "1.1.1.1, 203.0.113.7", "203.0.113.7"},
		{"direct client cannot forge", "203.0.113.7:5000", "1.1.1.1", "203.0.113.7"},
		{"no header", "172.18.0.2:5000", "", "172.18.0.2"},
		{"garbage header", "172.18.0.2:5000", "nonsense", "172.18.0.2"},
		{"IPv6 by /64", "172.18.0.2:5000", "2001:db8:1:2:3:4:5:6", "2001:db8:1:2::/64"},
	} {
		r := httptest.NewRequest("POST", "/admin/login", nil)
		r.RemoteAddr = c.remote
		if c.xff != "" {
			r.Header.Set("X-Forwarded-For", c.xff)
		}
		r.Header.Set("X-Real-IP", "9.9.9.9")
		r.Header.Set("True-Client-IP", "9.9.9.9")
		var got string
		ClientIP(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = ClientKey(r) })).ServeHTTP(nil, r)
		if got != c.want {
			t.Errorf("%s: key = %s, want %s", c.name, got, c.want)
		}
	}
}
