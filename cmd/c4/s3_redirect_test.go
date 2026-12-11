package main

import (
	"io/ioutil"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// c4 id -s to an S3 store claims "stored:" only for content the store
// holds. Through 1.0.26 the store's client followed redirects: a PUT
// answered 302 became a body-less GET whose 200 was taken as the store, and
// a 307 sent the bytes to another host; either way c4 id -s printed
// "stored:" and exited 0 with nothing stored. With no endpoint, a request
// whose region would send it to another host than
// BUCKET.s3.REGION.amazonaws.com is refused before anything is dialed;
// with an endpoint, the store's own region names work. Every server here
// is a local httptest fake; no request leaves the machine.

// cliFakeS3 stores PUTs and serves HEAD and GET. A PUT is answered with
// putRedirect and a Location of to when putRedirect is set; a path under
// /elsewhere answers 200, as a host a followed redirect lands on might.
type cliFakeS3 struct {
	mu          sync.Mutex
	objects     map[string][]byte
	requests    int
	putRedirect int
	to          string
	srv         *httptest.Server
}

func newCLIFakeS3(t *testing.T) *cliFakeS3 {
	t.Helper()
	f := &cliFakeS3{objects: map[string][]byte{}}
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := ioutil.ReadAll(r.Body)
		f.mu.Lock()
		defer f.mu.Unlock()
		f.requests++
		switch {
		case strings.HasPrefix(r.URL.Path, "/elsewhere"):
		case r.Method == "PUT" && f.putRedirect != 0:
			w.Header().Set("Location", f.to)
			w.WriteHeader(f.putRedirect)
		case r.Method == "PUT":
			f.objects[r.URL.Path] = body
		case r.Method == "HEAD" || r.Method == "GET":
			b, ok := f.objects[r.URL.Path]
			if !ok {
				w.WriteHeader(http.StatusNotFound)
				return
			}
			w.Write(b)
		default:
			w.WriteHeader(http.StatusBadRequest)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

// redirectPUT makes the fake answer every PUT with code and a Location of
// to. It takes the lock the handler reads them under.
func (f *cliFakeS3) redirectPUT(code int, to string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.putRedirect, f.to = code, to
}

func (f *cliFakeS3) counts() (requests, objects int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.requests, len(f.objects)
}

func s3Env(home, storeURL string) map[string]string {
	return map[string]string{
		"HOME":                  home,
		"C4_STORE":              storeURL,
		"C4_S3_ENDPOINT":        "",
		"AWS_ACCESS_KEY_ID":     "AKIDTEST",
		"AWS_SECRET_ACCESS_KEY": "SECRETTEST",
	}
}

func TestIDStoreToS3ClaimsOnlyWhatIsStored(t *testing.T) {
	bin := buildC4(t)
	tree := filepath.Join(t.TempDir(), "tree")
	if err := os.MkdirAll(filepath.Join(tree, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	os.WriteFile(filepath.Join(tree, "a.txt"), []byte("hello\n"), 0o644)
	os.WriteFile(filepath.Join(tree, "sub", "b.txt"), []byte("world\n"), 0o644)

	codes := []int{301, 302, 303, 307, 308}
	for _, code := range codes {
		for _, where := range []string{"same host", "another host"} {
			t.Run(strconv.Itoa(code)+" on PUT to "+where, func(t *testing.T) {
				f := newCLIFakeS3(t)
				var otherHits int32
				other := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
					atomic.AddInt32(&otherHits, 1)
				}))
				defer other.Close()
				to := f.srv.URL + "/elsewhere"
				if where == "another host" {
					to = other.URL + "/stolen"
				}
				f.redirectPUT(code, to)
				env := s3Env(t.TempDir(), "s3://bkt/c4/?endpoint="+url.QueryEscape(f.srv.URL))
				_, stderr, rc := runC4WithEnv(t, bin, env, "id", "-s", tree)
				_, objects := f.counts()
				if rc == 0 {
					t.Errorf("c4 id -s exited 0; the fake holds %d objects", objects)
				}
				if strings.Contains(stderr, "stored:") {
					t.Errorf("c4 id -s claimed a store with %d objects stored:\n%s", objects, stderr)
				}
				if !strings.Contains(stderr, strconv.Itoa(code)) {
					t.Errorf("stderr does not name the status %d:\n%s", code, stderr)
				}
				if n := atomic.LoadInt32(&otherHits); n != 0 {
					t.Errorf("the other host received %d requests", n)
				}
			})
		}
	}

	// With no endpoint the region is part of the host name. The region
	// "x@HOST:PORT/" makes a local TLS listener the host, and the listener
	// counts its connections. Only that form is run here: on a build
	// without the check, any other such region would send the request off
	// the machine (the store package's tests cover the others behind a
	// dialer that refuses anything but 127.0.0.1).
	t.Run("a region naming a host, no endpoint", func(t *testing.T) {
		var conns int32
		ln := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
		ln.Config.ConnState = func(_ net.Conn, st http.ConnState) {
			if st == http.StateNew {
				atomic.AddInt32(&conns, 1)
			}
		}
		ln.StartTLS()
		defer ln.Close()
		region := "x@" + strings.TrimPrefix(ln.URL, "https://") + "/"
		env := s3Env(t.TempDir(), "s3://bkt/c4/?region="+url.QueryEscape(region))
		_, stderr, rc := runC4WithEnv(t, bin, env, "id", "-s", tree)
		if rc == 0 || strings.Contains(stderr, "stored:") {
			t.Errorf("c4 id -s: rc %d, stderr:\n%s", rc, stderr)
		}
		if !strings.Contains(stderr, region) {
			t.Errorf("stderr does not name the region %q:\n%s", region, stderr)
		}
		if n := atomic.LoadInt32(&conns); n != 0 {
			t.Errorf("the host the region named received %d connections", n)
		}
	})

	// With an endpoint the region is only in the signature: a store that
	// names its regions as it likes works, as it did through 1.0.26.
	for _, region := range []string{"RegionOne", "eu_west"} {
		t.Run("region "+region+" with an endpoint", func(t *testing.T) {
			f := newCLIFakeS3(t)
			checkCLIRoundTrip(t, bin, tree, s3Env(t.TempDir(), "s3://bkt/c4/?region="+url.QueryEscape(region)+"&endpoint="+url.QueryEscape(f.srv.URL)))
		})
	}

	t.Run("an ordinary store", func(t *testing.T) {
		f := newCLIFakeS3(t)
		checkCLIRoundTrip(t, bin, tree, s3Env(t.TempDir(), "s3://bkt/c4/?endpoint="+url.QueryEscape(f.srv.URL)))
	})
}

// checkCLIRoundTrip stores tree with c4 id -s and reads the description
// back with c4 cat.
func checkCLIRoundTrip(t *testing.T, bin, tree string, env map[string]string) {
	t.Helper()
	stdout, stderr, rc := runC4WithEnv(t, bin, env, "id", "-s", tree)
	if rc != 0 || !strings.Contains(stderr, "stored: ") {
		t.Fatalf("c4 id -s: rc %d, stderr:\n%s", rc, stderr)
	}
	id := strings.Fields(stderr[strings.Index(stderr, "stored: ")+len("stored: "):])[0]
	got, stderr2, rc := runC4WithEnv(t, bin, env, "cat", id)
	if rc != 0 || got != stdout {
		t.Errorf("c4 cat %s: rc %d, stderr %s\ngot:\n%s\nwant:\n%s", id, rc, stderr2, got, stdout)
	}
}
