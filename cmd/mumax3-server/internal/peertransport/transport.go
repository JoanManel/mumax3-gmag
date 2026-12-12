// Package peertransport centralizes the protected origin's HTTP trust rules.
package peertransport

import (
 "crypto/sha256"
 "crypto/tls"
 "crypto/x509"
 "encoding/hex"
 "errors"
 "net"
 "net/http"
 "os"
 "path/filepath"
 "strconv"
 "time"
)

// ReadCA loads an explicitly selected trust bundle; no silent empty bundle.
func ReadCA(path string)([]byte,error){
 if !filepath.IsAbs(path){return nil,errors.New("absolute CA path required")}
 info,e:=os.Lstat(path)
 if e!=nil{return nil,e}
 if !info.Mode().IsRegular()||info.Size()<=0||info.Size()>1024*1024{return nil,errors.New("invalid CA file")}
 b,e:=os.ReadFile(path)
 if e!=nil{return nil,e}
 if len(b)==0||len(b)>1024*1024{return nil,errors.New("invalid CA file")}
 return b,nil
}

// New permits cleartext only on literal loopback. A nonempty trust bundle
// selects TLS without any downgrade, system root fallback or proxy.
func New(address string,ca []byte)(string,*http.Transport,error){
 host,port,e:=net.SplitHostPort(address)
 p,pe:=strconv.Atoi(port)
 ip:=net.ParseIP(host)
 if e!=nil||pe!=nil||p<1||p>65535||strconv.Itoa(p)!=port||ip==nil||ip.IsUnspecified(){return "",nil,errors.New("invalid literal protected origin address")}
 tr:=&http.Transport{DisableKeepAlives:true,Proxy:nil,TLSNextProto:map[string]func(string,*tls.Conn)http.RoundTripper{}}
 if len(ca)==0{
  if !ip.IsLoopback(){return "",nil,errors.New("TLS required outside loopback")}
  return "http",tr,nil
 }
 pool:=x509.NewCertPool()
 if !pool.AppendCertsFromPEM(ca){return "",nil,errors.New("invalid explicit origin trust bundle")}
 tr.TLSClientConfig=&tls.Config{RootCAs:pool,ServerName:host,MinVersion:tls.VersionTLS13}
 return "https",tr,nil
}
func Client(tr *http.Transport,timeout time.Duration)*http.Client{
 return &http.Client{Transport:tr,Timeout:timeout,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
}
func Digest(ca []byte)string{
 if len(ca)==0{return ""}
 h:=sha256.Sum256(ca)
 return hex.EncodeToString(h[:])
}
