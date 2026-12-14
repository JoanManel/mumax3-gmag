// Package browseraccess implements an explicit trusted-client browser policy.
// The ephemeral capability limits browser requests to the intended origin;
// it is not user authentication. Any allowed client can obtain it.
package browseraccess

import (
 "crypto/rand"
 "crypto/subtle"
 "encoding/hex"
 "errors"
 "net"
 "net/http"
 "net/netip"
 "strings"
)

const Header = "X-GMAG-Browser"
const marker = "<!-- GMAG_BROWSER_ACCESS -->"

type Access struct {
 clients []netip.Prefix
 capability string
}

// New accepts canonical, explicit CIDRs. Empty disables trusted access.
// Never infer trust from forwarded headers, DNS or connection failure.
func New(config string)(*Access,error){
 if config==""{return nil,nil}
 a:=&Access{}
 seen:=map[netip.Prefix]bool{}
 for _,s:=range strings.Split(config,","){
  p,e:=netip.ParsePrefix(s)
  if e!=nil||p.String()!=s||p!=p.Masked()||p.Bits()==0||p.Addr().IsUnspecified()||seen[p]||len(a.clients)>=64{
   return nil,errors.New("invalid trusted browser client CIDR")
  }
  seen[p]=true;a.clients=append(a.clients,p)
 }
 var secret [32]byte
 if _,e:=rand.Read(secret[:]);e!=nil{return nil,e}
 a.capability=hex.EncodeToString(secret[:])
 return a,nil
}

// DirectClient checks the actual peer against explicit CIDRs, not forwarded headers.
func(a *Access) DirectClient(r *http.Request)bool{return a.client(r)}

func(a *Access) client(r *http.Request)bool{
 if a==nil{return false}
 host,_,e:=net.SplitHostPort(r.RemoteAddr);if e!=nil{return false}
 ip,e:=netip.ParseAddr(host);if e!=nil{return false}
 ip=ip.Unmap()
 for _,p:=range a.clients{if p.Contains(ip){return true}}
 return false
}

// Page never includes the persistent admin token. It exposes a runtime-only
// browser capability exclusively to allowed direct clients, in a no-store
// page whose caller has already checked the exact Host and Origin.
func(a *Access) Page(page string,r *http.Request)string{
 if !a.client(r){return page}
 return strings.Replace(page,marker,`<meta name="gmag-browser-access" content="`+a.capability+`">`,1)
}

// Allows is only consulted on explicitly enumerated ordinary routes.
// Require a same-origin POST (browser-generated Origin) and a non-simple
// header. No CORS, cookies, URL credentials or forwarded address trust.
func(a *Access) Allows(r *http.Request,origin string)bool{
 if !a.client(r)||r.Header.Get("Authorization")!=""{return false}
 if site:=r.Header.Get("Sec-Fetch-Site");site!=""&&site!="same-origin"{return false}
 if r.Method=="POST"{
  if r.Header.Get("Origin")!=origin||r.Header.Get("Content-Type")!="application/json"{return false}
 }else if r.Method!="GET"{return false}
 return subtle.ConstantTimeCompare([]byte(r.Header.Get(Header)),[]byte(a.capability))==1
}
