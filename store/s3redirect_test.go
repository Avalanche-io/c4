package store

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"io/ioutil"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
)

// The S3 store follows no redirect. A 3xx is S3's answer, and every verb
// that checks the status refuses it, naming it. Following one turned a PUT
// into a body-less GET whose 200 was taken as a store, or sent the body to
// whatever host the Location named, and Put returned nil either way. With
// no endpoint every request goes to exactly BUCKET.s3.REGION.amazonaws.com,
// and one whose bucket or region would send it elsewhere is refused before
// anything is dialed; with an endpoint the host is the endpoint's, and the
// store's own region names work. Every server here is a local httptest
// fake, and every store with no endpoint dials only 127.0.0.1 (localOnly).

// fakeS3 is an in-memory S3: PUT stores, HEAD and GET serve, DELETE
// removes, and the multipart calls complete an upload. Until redirects is
// cleared, a request whose method is in redirects is answered with that
// status and a Location of to.
type fakeS3 struct {
	mu        sync.Mutex
	objects   map[string][]byte
	requests  []string
	redirects map[string]int
	to        string
	srv       *httptest.Server
}

func newFakeS3(t *testing.T) *fakeS3 {
	t.Helper()
	f := &fakeS3{objects: map[string][]byte{}, redirects: map[string]int{}}
	f.srv = httptest.NewServer(f)
	t.Cleanup(f.srv.Close)
	return f
}

func (f *fakeS3) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := ioutil.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	f.requests = append(f.requests, r.Method+" "+r.URL.RequestURI())
	// Where a same-host redirect points: answered 200, so a client that
	// follows the redirect sees success there.
	if strings.HasPrefix(r.URL.Path, "/elsewhere") {
		return
	}
	if code, ok := f.redirects[r.Method]; ok {
		w.Header().Set("Location", f.to)
		w.WriteHeader(code)
		return
	}
	q := r.URL.Query()
	switch {
	case r.Method == "POST" && hasKey(q, "uploads"):
		io.WriteString(w, "<InitiateMultipartUploadResult><UploadId>u1</UploadId></InitiateMultipartUploadResult>")
	case r.Method == "PUT" && q.Get("uploadId") != "":
		f.objects[r.URL.Path+"#"+q.Get("partNumber")] = body
		w.Header().Set("ETag", `"e`+q.Get("partNumber")+`"`)
	case r.Method == "POST" && q.Get("uploadId") != "":
		var all []byte
		for i := 1; ; i++ {
			p, ok := f.objects[r.URL.Path+"#"+strconv.Itoa(i)]
			if !ok {
				break
			}
			all = append(all, p...)
			delete(f.objects, r.URL.Path+"#"+strconv.Itoa(i))
		}
		f.objects[r.URL.Path] = all
		io.WriteString(w, "<CompleteMultipartUploadResult></CompleteMultipartUploadResult>")
	case r.Method == "DELETE" && q.Get("uploadId") != "":
		w.WriteHeader(http.StatusNoContent)
	case r.Method == "PUT":
		f.objects[r.URL.Path] = body
	case r.Method == "HEAD" || r.Method == "GET":
		b, ok := f.objects[r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		w.Write(b)
	case r.Method == "DELETE":
		delete(f.objects, r.URL.Path)
		w.WriteHeader(http.StatusNoContent)
	default:
		w.WriteHeader(http.StatusBadRequest)
	}
}

func hasKey(q url.Values, k string) bool {
	_, ok := q[k]
	return ok
}

// redirect makes the fake answer each of methods with code and a Location
// of to. It takes the lock the handler reads them under.
func (f *fakeS3) redirect(code int, to string, methods ...string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.to = to
	for _, m := range methods {
		f.redirects[m] = code
	}
}

func (f *fakeS3) seen() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.requests...)
}

func (f *fakeS3) stored() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.objects)
}

// otherHost is a second server that records every request it receives
// and answers 200 with some bytes, as a host a redirect could point to.
type otherHost struct {
	hits int32
	srv  *httptest.Server
}

func newOtherHost(t *testing.T) *otherHost {
	t.Helper()
	o := &otherHost{}
	o.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&o.hits, 1)
		io.WriteString(w, "other host's bytes")
	}))
	t.Cleanup(o.srv.Close)
	return o
}

var redirectCodes = []int{
	http.StatusMovedPermanently,  // 301
	http.StatusFound,             // 302
	http.StatusSeeOther,          // 303
	http.StatusTemporaryRedirect, // 307
	http.StatusPermanentRedirect, // 308
}

func TestS3PutRefusesARedirect(t *testing.T) {
	for _, code := range redirectCodes {
		for _, where := range []string{"same host", "another host"} {
			t.Run(strconv.Itoa(code)+" to "+where, func(t *testing.T) {
				f := newFakeS3(t)
				other := newOtherHost(t)
				to := f.srv.URL + "/elsewhere"
				if where == "another host" {
					to = other.srv.URL + "/stolen"
				}
				f.redirect(code, to, "PUT")
				s := NewS3Store("bkt", "c4/", "us-east-1", f.srv.URL, "AKID", "SECRET")
				_, err := s.Put(strings.NewReader("content\n"))
				if err == nil {
					t.Fatalf("Put returned no error; the fake saw %v and holds %d objects", f.seen(), f.stored())
				}
				if !strings.Contains(err.Error(), strconv.Itoa(code)) {
					t.Errorf("Put error %q does not name the status %d", err, code)
				}
				if n := atomic.LoadInt32(&other.hits); n != 0 {
					t.Errorf("the other host received %d requests", n)
				}
				for _, r := range f.seen() {
					if strings.Contains(r, "/elsewhere") {
						t.Errorf("the redirect was followed: %s", r)
					}
				}
			})
		}
	}
}

func TestS3MultipartRefusesARedirect(t *testing.T) {
	big := bytes.Repeat([]byte("x"), multipartThreshold+1)
	for _, verb := range []string{"initiate", "part", "complete"} {
		t.Run(verb, func(t *testing.T) {
			other := newOtherHost(t)
			to := other.srv.URL + "/stolen"
			f := &fakeS3{objects: map[string][]byte{}, redirects: map[string]int{}}
			// Only the step under test is redirected: the fake answers the
			// others as S3 would.
			f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				q := r.URL.Query()
				step := map[string]bool{
					"initiate": r.Method == "POST" && hasKey(q, "uploads"),
					"part":     r.Method == "PUT" && q.Get("uploadId") != "",
					"complete": r.Method == "POST" && q.Get("uploadId") != "",
				}
				if step[verb] {
					ioutil.ReadAll(r.Body)
					w.Header().Set("Location", to)
					w.WriteHeader(http.StatusTemporaryRedirect)
					return
				}
				f.ServeHTTP(w, r)
			}))
			defer f.srv.Close()
			s := NewS3Store("bkt", "c4/", "us-east-1", f.srv.URL, "AKID", "SECRET")
			if _, err := s.Put(bytes.NewReader(big)); err == nil || !strings.Contains(err.Error(), "307") {
				t.Fatalf("Put = %v, want an error naming 307", err)
			}
			if n := atomic.LoadInt32(&other.hits); n != 0 {
				t.Errorf("the other host received %d requests", n)
			}
		})
	}
}

func TestS3ReadsAndRemoveRefuseARedirect(t *testing.T) {
	for _, code := range redirectCodes {
		t.Run(strconv.Itoa(code), func(t *testing.T) {
			f := newFakeS3(t)
			other := newOtherHost(t)
			s := NewS3Store("bkt", "c4/", "us-east-1", f.srv.URL, "AKID", "SECRET")
			id, err := s.Put(strings.NewReader("content\n"))
			if err != nil {
				t.Fatal(err)
			}
			f.redirect(code, other.srv.URL+"/stolen", "HEAD", "GET", "DELETE")

			if s.Has(id) {
				t.Error("Has followed a redirect and answered true")
			}
			if rc, err := s.Open(id); err == nil {
				b, _ := ioutil.ReadAll(rc)
				rc.Close()
				t.Errorf("Open followed a redirect and read %q", b)
			} else if !strings.Contains(err.Error(), strconv.Itoa(code)) {
				t.Errorf("Open error %q does not name the status %d", err, code)
			}
			if err := s.Remove(id); err == nil {
				t.Error("Remove followed a redirect and returned nil")
			} else if !strings.Contains(err.Error(), strconv.Itoa(code)) {
				t.Errorf("Remove error %q does not name the status %d", err, code)
			}
			if n := atomic.LoadInt32(&other.hits); n != 0 {
				t.Errorf("the other host received %d requests", n)
			}
			if f.stored() != 1 {
				t.Errorf("the fake holds %d objects, want the 1 stored", f.stored())
			}
		})
	}
}

// localOnly replaces s's transport with one that dials only 127.0.0.1 and
// records every address it is asked to dial, so a test of a bucket or region
// that moves the host can never reach the network, on any build, and can
// see what was attempted. The client, and so its redirect policy, is kept.
func localOnly(s *S3Store) func() []string {
	var mu sync.Mutex
	var dials []string
	s.client.Transport = &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		mu.Lock()
		dials = append(dials, addr)
		mu.Unlock()
		if !strings.HasPrefix(addr, "127.0.0.1:") {
			return nil, fmt.Errorf("test: refused a dial to %s", addr)
		}
		return (&net.Dialer{}).DialContext(ctx, network, addr)
	}}
	return func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), dials...)
	}
}

// With no endpoint every request goes to exactly BUCKET.s3.REGION.amazonaws.com.
// A bucket or region holding a delimiter parses into another host; the
// request is refused before anything is dialed, through the s3:// URL (for
// a region) and through NewS3Store (for either), and on the multipart
// abort, the one request that doesn't go through doWithRetry.
func TestS3RequestGoesToTheHostBuilt(t *testing.T) {
	setenv(t, "AWS_ACCESS_KEY_ID", "AKID")
	setenv(t, "AWS_SECRET_ACCESS_KEY", "SECRET")
	setenv(t, "C4_S3_ENDPOINT", "")
	regions := []string{"us-east-1/x", "us-east-1:9", "us-east-1#", "us-east-1?x", "x@127.0.0.1", "x@bkt.s3.y"}
	for _, region := range regions {
		t.Run("region "+region+" in the URL", func(t *testing.T) {
			s, err := openS3Configured("s3://bkt/c4/?region=" + url.QueryEscape(region))
			if err != nil {
				t.Fatalf("open: %v", err)
			}
			checkRefused(t, s, region)
		})
		t.Run("region "+region+" in NewS3Store", func(t *testing.T) {
			checkRefused(t, NewS3Store("bkt", "c4/", region, "", "AKID", "SECRET"), region)
		})
	}
	for _, bucket := range []string{"evil.example/", "bkt#x", "bkt?x"} {
		t.Run("bucket "+bucket+" in NewS3Store", func(t *testing.T) {
			checkRefused(t, NewS3Store(bucket, "c4/", "us-east-1", "", "AKID", "SECRET"), bucket)
		})
	}
	// A bucket that addresses another bucket: "evil@bkt" parses to the host
	// bkt.s3.us-east-1.amazonaws.com ("evil" becomes userinfo), and the
	// signature is made for that host, so through 1.0.26 a store given one
	// bucket silently read and wrote another. It is refused like the rest.
	t.Run("bucket evil@bkt addresses bucket bkt", func(t *testing.T) {
		checkRefused(t, NewS3Store("evil@bkt", "c4/", "us-east-1", "", "AKID", "SECRET"), "evil@bkt")
	})

	// "x@HOST:PORT/", as a region or as a bucket, makes HOST:PORT the host.
	// The listener counts the connections it receives.
	var conns int32
	ln := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	ln.Config.ConnState = func(_ net.Conn, st http.ConnState) {
		if st == http.StateNew {
			atomic.AddInt32(&conns, 1)
		}
	}
	ln.StartTLS()
	defer ln.Close()
	hostport := strings.TrimPrefix(ln.URL, "https://")
	named := "x@" + hostport + "/"
	for _, s := range []*S3Store{
		NewS3Store("bkt", "c4/", named, "", "AKID", "SECRET"),
		NewS3Store(named, "c4/", "us-east-1", "", "AKID", "SECRET"),
	} {
		// Before anything is sent: this must never reach a host that isn't
		// the local listener.
		if u, err := url.Parse(s.objectURL("c4/k")); err != nil || u.Host != hostport {
			t.Fatalf("the URL %q would not go to the local listener %s; not running", s.objectURL("c4/k"), hostport)
		}
		checkRefused(t, s, named)
	}
	if n := atomic.LoadInt32(&conns); n != 0 {
		t.Errorf("the host the bucket or region named received %d connections", n)
	}
}

// checkRefused checks that a request from s is refused, naming the text
// that moved the host, and that nothing was dialed: through doWithRetry
// (Open) and through the multipart abort. A region or bucket holding ':' or
// a backslash makes the URL unparseable, so Go refuses those before the check is
// reached, on 1.0.26 too; either way nothing is sent.
func checkRefused(t *testing.T, s *S3Store, named string) {
	t.Helper()
	dials := localOnly(s)
	if _, err := s.Open(testID("content\n")); err == nil || !strings.Contains(err.Error(), named) {
		t.Errorf("Open = %v, want a refusal naming %q", err, named)
	}
	s.abortMultipart("c4/k", "u1")
	if d := dials(); len(d) != 0 {
		t.Errorf("dials attempted: %v", d)
	}
}

// An ordinary AWS bucket and region pass the check, and the request goes to
// exactly the host built from them, its case, dots and underscores as
// written, through NewS3Store and through the s3:// URL. The dial is
// refused by localOnly, so nothing leaves the machine.
func TestS3OrdinaryAWSHostsPassTheCheck(t *testing.T) {
	setenv(t, "AWS_ACCESS_KEY_ID", "AKID")
	setenv(t, "AWS_SECRET_ACCESS_KEY", "SECRET")
	setenv(t, "C4_S3_ENDPOINT", "")
	for _, c := range []struct{ bucket, region string }{
		{"bkt", "us-east-1"}, {"bkt", "eu-west-1"}, {"my.dotted.bucket", "us-east-1"},
		{"MyBucket", "us-east-1"}, {"my_bucket", "us-east-1"}, {"bkt", "US-EAST-1"},
	} {
		want := c.bucket + ".s3." + c.region + ".amazonaws.com:443"
		for _, how := range []string{"NewS3Store", "URL"} {
			t.Run(c.bucket+" "+c.region+" via "+how, func(t *testing.T) {
				s := NewS3Store(c.bucket, "c4/", c.region, "", "AKID", "SECRET")
				if how == "URL" {
					var err error
					if s, err = openS3Configured("s3://" + c.bucket + "/c4/?region=" + url.QueryEscape(c.region)); err != nil {
						t.Fatalf("open: %v", err)
					}
				}
				dials := localOnly(s)
				// The abort makes one request, with no retry.
				s.abortMultipart("c4/k", "u1")
				if d := dials(); len(d) != 1 || d[0] != want {
					t.Errorf("dials %v, want exactly [%s]", d, want)
				}
			})
		}
	}
}

// With an endpoint the region is only in the signature, so a store that
// names its regions as it likes (RegionOne, eu_west) works as it did
// through 1.0.26: through the s3:// URL, with endpoint= or C4_S3_ENDPOINT,
// and through NewS3Store.
func TestS3RegionWithAnEndpointIsTheStores(t *testing.T) {
	setenv(t, "AWS_ACCESS_KEY_ID", "AKID")
	setenv(t, "AWS_SECRET_ACCESS_KEY", "SECRET")
	for _, region := range []string{"RegionOne", "eu_west"} {
		for _, how := range []string{"endpoint=", "C4_S3_ENDPOINT", "NewS3Store"} {
			t.Run(region+" via "+how, func(t *testing.T) {
				f := newFakeS3(t)
				var s *S3Store
				switch how {
				case "NewS3Store":
					s = NewS3Store("bkt", "c4/", region, f.srv.URL, "AKID", "SECRET")
				case "C4_S3_ENDPOINT":
					setenv(t, "C4_S3_ENDPOINT", f.srv.URL)
					fallthrough
				default:
					raw := "s3://bkt/c4/?region=" + url.QueryEscape(region)
					if how == "endpoint=" {
						setenv(t, "C4_S3_ENDPOINT", "")
						raw += "&endpoint=" + url.QueryEscape(f.srv.URL)
					}
					var err error
					if s, err = openS3Configured(raw); err != nil {
						t.Fatalf("open: %v", err)
					}
				}
				dials := localOnly(s)
				checkRoundTrip(t, s, []byte("content\n"))
				if f.stored() != 0 {
					t.Errorf("the fake holds %d objects after Remove", f.stored())
				}
				if len(dials()) == 0 {
					t.Error("no request reached the fake")
				}
			})
		}
	}
}

// An ordinary store still works: put, has, open and remove, single and
// multipart.
func TestS3RoundTripWithoutRedirects(t *testing.T) {
	for _, content := range [][]byte{[]byte("content\n"), bytes.Repeat([]byte("y"), multipartThreshold+1)} {
		f := newFakeS3(t)
		checkRoundTrip(t, NewS3Store("bkt", "c4/", "us-east-1", f.srv.URL, "AKID", "SECRET"), content)
	}
}

// checkRoundTrip puts content, finds it, reads it back and removes it.
func checkRoundTrip(t *testing.T, s *S3Store, content []byte) {
	t.Helper()
	id, err := s.Put(bytes.NewReader(content))
	if err != nil {
		t.Fatalf("Put: %v", err)
	}
	if !s.Has(id) {
		t.Fatal("Has = false after Put")
	}
	rc, err := s.Open(id)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	got, _ := ioutil.ReadAll(rc)
	rc.Close()
	if !bytes.Equal(got, content) {
		t.Fatalf("Open read %d bytes, want %d", len(got), len(content))
	}
	if err := s.Remove(id); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	if s.Has(id) {
		t.Fatal("Has = true after Remove")
	}
}

// setenv sets an environment variable for the rest of the test (t.Setenv
// is Go 1.17; this module builds with 1.16).
func setenv(t *testing.T, k, v string) {
	t.Helper()
	old, had := os.LookupEnv(k)
	os.Setenv(k, v)
	t.Cleanup(func() {
		if had {
			os.Setenv(k, old)
		} else {
			os.Unsetenv(k)
		}
	})
}
