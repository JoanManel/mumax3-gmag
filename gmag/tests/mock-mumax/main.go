// mock-mumax is a test-only CLI fixture. It never uses CUDA or evaluates scripts.
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"github.com/mumax/3/httpfs"
)

func loopbackURL(raw string) (*url.URL, error) {
	u, err := url.Parse(raw)
	if err != nil {
		return nil, err
	}
	ip := net.ParseIP(u.Hostname())
	if u.Scheme != "http" || ip == nil || !ip.IsLoopback() || u.Port() == "" || u.User != nil || u.RawQuery != "" || u.Fragment != "" || path.Clean(u.Path) != u.Path || !strings.HasSuffix(u.Path, ".mx3") || strings.Contains(u.Path, "\\") {
		return nil, errors.New("mock requires a literal loopback HTTP .mx3 input URL")
	}
	return u, nil
}

func visibleDevices(getenv func(string) (string, bool)) ([]string, error) {
	raw, ok := getenv("GMAG_MOCK_UUIDS")
	if !ok {
		return nil, errors.New("GMAG_MOCK_UUIDS fixture required")
	}
	ids := []string(nil)
	known := map[string]bool{}
	if raw != "" {
		ids = strings.Split(raw, ",")
	}
	for _, id := range ids {
		if !strings.HasPrefix(id, "GPU-") || known[id] || strings.TrimSpace(id) != id {
			return nil, errors.New("invalid mock GPU fixture")
		}
		known[id] = true
	}
	mask, set := getenv("CUDA_VISIBLE_DEVICES")
	if !set {
		return ids, nil
	}
	if mask == "" {
		return nil, nil
	}
	out := strings.Split(mask, ",")
	seen := map[string]bool{}
	for _, id := range out {
		if !known[id] || seen[id] {
			return nil, errors.New("unsupported or unknown mock GPU mask")
		}
		seen[id] = true
	}
	return out, nil
}

// Optional single-job barrier in a private, pre-existing local directory.
// The harness must use a fresh directory per simulated job.
func barrier(ctx context.Context, dir string) error {
	if dir == "" {
		return nil
	}
	if !filepath.IsAbs(dir) {
		return errors.New("absolute mock control directory required")
	}
	f, err := os.OpenFile(filepath.Join(dir, "started"), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		return err
	}
	if err = f.Close(); err != nil {
		return err
	}
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for {
		if _, err := os.Stat(filepath.Join(dir, "release")); err == nil {
			return nil
		} else if !os.IsNotExist(err) {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-ticker.C:
		}
	}
}

func run(args []string, getenv func(string) (string, bool), stdout, stderr io.Writer) int {
	fail := func(err error) int { fmt.Fprintln(stderr, "mock-mumax:", err); return 2 }
	// Inventory fixture for the actual controlled worker service tests.
	if len(args)==2&&args[0]=="--query-gpu=uuid"&&args[1]=="--format=csv,noheader,nounits"{
		raw,ok:=getenv("GMAG_MOCK_UUIDS");if !ok{return fail(errors.New("inventory fixture required"))}
		if raw!=""{fmt.Fprintln(stdout,strings.ReplaceAll(raw,",","\n"))}
		return 0
	}
	fs := flag.NewFlagSet("mock-mumax", flag.ContinueOnError)
	fs.SetOutput(stderr)
	test := fs.Bool("test", false, "probe fixture GPU")
	version := fs.Bool("v", true, "version")
	gpu := fs.Int("gpu", 0, "effective fixture ordinal")
	gui := fs.String("http", "", "optional synthetic loopback GUI")
	_ = fs.String("cache", "", "accepted, no cache written")
	_ = fs.Bool("f", false, "accepted, no destructive action")
	if err := fs.Parse(args); err != nil {
		return 2
	}
	ids, err := visibleDevices(getenv)
	if err != nil {
		return fail(err)
	}
	if *gpu < 0 || *gpu >= len(ids) {
		return fail(errors.New("invalid fixture ordinal"))
	}
	if *version {
		fmt.Fprintln(stdout, "mock-mumax SYNTHETIC TEST ONLY")
		fmt.Fprintf(stdout, "GPU info: mock fixture %s\n", ids[*gpu])
	}
	if *test {
		if forbidden,_:=getenv("GMAG_MOCK_FORBID_PROBE");forbidden=="1"{return fail(errors.New("unexpected simulator probe"))}
		if fs.NArg() != 0 { return fail(errors.New("unexpected probe input")) }
		return 0
	}
	if fs.NArg() != 1 {
		return fail(errors.New("one mock input required"))
	}
	u, err := loopbackURL(fs.Arg(0))
	if err != nil {
		return fail(err)
	}
	// Read via the same httpfs API as the original engine, but never execute.
	if _, err = httpfs.Read(u.String()); err != nil {
		return fail(err)
	}
 if *gui=="127.0.0.1:0"{
  l,e:=net.Listen("tcp4",*gui);if e!=nil{return fail(e)}
  srv:=&http.Server{Handler:http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
   fmt.Fprint(w,"SYNTHETIC TEST GUI "+r.Method)
  }),ReadHeaderTimeout:time.Second}
  defer srv.Close()
  go func(){_ = srv.Serve(l)}()
  report:=*u
  report.Path=strings.TrimSuffix(u.Path,".mx3")+".out/gui";report.RawPath=""
  if e=httpfs.Put(report.String(),[]byte(l.Addr().String()));e!=nil{return fail(e)}
 }
 if partial,_:=getenv("GMAG_MOCK_PARTIAL_OUTPUT");partial=="1"{
  partialURL:=*u
  partialURL.Path=strings.TrimSuffix(u.Path,".mx3")+".out/mock-partial.txt";partialURL.RawPath=""
  if e:=httpfs.Put(partialURL.String(),[]byte("SYNTHETIC PARTIAL OUTPUT\n"));e!=nil{return fail(e)}
 }
	dir, _ := getenv("GMAG_MOCK_CONTROL_DIR")
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err = barrier(ctx, dir); err != nil {
		return fail(err)
	}
	raw, _ := getenv("GMAG_MOCK_EXIT")
	if raw != "" {
		code, err := strconv.Atoi(raw)
		if err != nil || code < 0 || code > 125 {
			return fail(errors.New("invalid mock exit code"))
		}
		if code != 0 {
			fmt.Fprintln(stderr, "mock-mumax: injected failure")
			return code
		}
	}
	u.Path = strings.TrimSuffix(u.Path, ".mx3") + ".out/mock-result.txt"
	u.RawPath = ""
	if err = httpfs.Put(u.String(), []byte("SYNTHETIC TEST ONLY\nGPU="+ids[*gpu]+"\n")); err != nil {
		return fail(err)
	}
	fmt.Fprintln(stdout, "mock-mumax: synthetic completion")
	return 0
}

func main() {
	// Test fixture only. Do not follow redirects to other network destinations.
	http.DefaultClient = &http.Client{Timeout: 5*time.Second, Transport: &http.Transport{Proxy:nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	os.Exit(run(os.Args[1:], os.LookupEnv, os.Stdout, os.Stderr))
}
