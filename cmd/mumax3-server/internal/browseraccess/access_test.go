package browseraccess

import (
 "net/http/httptest"
 "strings"
 "testing"
)

func TestExplicitBrowserScope(t *testing.T){
 for _,s:=range []string{"0.0.0.0/0","::/0","192.0.2.1/24","127.0.0.1/32,127.0.0.1/32","127.0.0.1"," 127.0.0.1/32"}{
  if _,e:=New(s);e==nil{t.Fatal("accepted invalid",s)}
 }
 a,e:=New("127.0.0.1/32,192.0.2.0/24");if e!=nil{t.Fatal(e)}
 r:=httptest.NewRequest("GET","http://127.0.0.1:1234/",nil)
 r.RemoteAddr="127.0.0.1:4567"
 if !strings.Contains(a.Page(marker,r),a.capability){t.Fatal("missing trusted page")}
 r.RemoteAddr="198.51.100.1:4567";r.Header.Set("X-Forwarded-For","127.0.0.1")
 if strings.Contains(a.Page(marker,r),a.capability){t.Fatal("untrusted page")}
 r.Header.Set(Header,a.capability)
 if a.Allows(r,"http://127.0.0.1:1234"){t.Fatal("untrusted request")}
 r.RemoteAddr="192.0.2.1:4567"
 if !a.Allows(r,"http://127.0.0.1:1234"){t.Fatal("trusted GET")}
 r.Header.Set("Sec-Fetch-Site","cross-site")
 if a.Allows(r,"http://127.0.0.1:1234"){t.Fatal("cross-site")}
 r.Header.Del("Sec-Fetch-Site")
 r.Method="POST"
 if a.Allows(r,"http://127.0.0.1:1234"){t.Fatal("missing origin")}
 r.Header.Set("Origin","http://127.0.0.1:1234")
 r.Header.Set("Content-Type","application/json")
 if !a.Allows(r,"http://127.0.0.1:1234"){t.Fatal("same origin")}
 r.Header.Set("Authorization","Bearer invalid")
 if a.Allows(r,"http://127.0.0.1:1234"){t.Fatal("bad bearer fallback")}
 var disabled *Access
 if disabled.Allows(r,"http://127.0.0.1:1234")||disabled.Page(marker,r)!=marker{t.Fatal("disabled policy")}
}
