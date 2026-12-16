package main

import (
 "crypto/sha256"
 "crypto/subtle"
 "crypto/tls"
 "crypto/x509"
 "encoding/hex"
 "encoding/json"
 "flag"
 "fmt"
 "io"
 "log"
 "mime"
 "net"
 "net/http"
 "os"
 "time"
)

var (
 flagGPUAuthority=flag.String("gpu-authority","local","managed mode authority: local or remote")
 flagGPUAdminListen=flag.String("gpu-admin-listen","","remote GPU control HTTPS listen address")
 flagGPUAdminCert=flag.String("gpu-admin-cert","","remote control server certificate PEM")
 flagGPUAdminKey=flag.String("gpu-admin-key","","remote control server private key PEM")
 flagGPUAdminCA=flag.String("gpu-admin-client-ca","","trusted client CA PEM")
 flagGPUAdminPin=flag.String("gpu-admin-client-sha256","","authorized client leaf certificate SHA-256 (hex)")
)
func validateRemoteFlags() error {
 switch *flagGPUAuthority {
 case "local":
  if *flagGPUAdminListen!="" || *flagGPUAdminCert!="" || *flagGPUAdminKey!="" || *flagGPUAdminCA!="" || *flagGPUAdminPin!="" {return fmt.Errorf("remote TLS flags require -gpu-authority=remote")}
  return nil
 case "remote":
  if *flagGPUMode!="managed" {return fmt.Errorf("remote authority requires -gpu-mode=managed")}
  if *flagGPUAdminListen=="" || *flagGPUAdminCert=="" || *flagGPUAdminKey=="" || *flagGPUAdminCA=="" {return fmt.Errorf("remote authority requires listen address, certificate, key and client CA")}
  pin,e:=hex.DecodeString(*flagGPUAdminPin)
  if e!=nil || len(pin)!=sha256.Size {return fmt.Errorf("remote authority requires an exact SHA-256 client certificate fingerprint")}
  return nil
 default:return fmt.Errorf("invalid GPU authority %q",*flagGPUAuthority)
 }
}
func clientPinned(s tls.ConnectionState,pin []byte) bool {
 if len(s.VerifiedChains)==0 || len(s.PeerCertificates)==0 {return false}
 sum:=sha256.Sum256(s.PeerCertificates[0].Raw)
 return subtle.ConstantTimeCompare(sum[:],pin)==1
}
func remoteTLS(cert tls.Certificate,ca *x509.CertPool,pin []byte) *tls.Config {
 return &tls.Config{MinVersion:tls.VersionTLS13,Certificates:[]tls.Certificate{cert},
  ClientAuth:tls.RequireAndVerifyClientCert,ClientCAs:ca,
  VerifyConnection:func(s tls.ConnectionState)error{if !clientPinned(s,pin){return fmt.Errorf("unauthorized administrator certificate")};return nil}}
}
func remoteGPUHandler(pin []byte) http.Handler {
 mux:=http.NewServeMux()
 mux.HandleFunc("/gpu-control/status",gpuStatusHTTP)
 mux.HandleFunc("/node/info",nodeInfoHTTP)
 mux.HandleFunc("/gpu-control/permission",applyPermissionJSON)
 mux.HandleFunc("/gpu-control/all",remoteGPUAll)
 return http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){
  if *flagGPUMode!="managed" || *flagGPUAuthority!="remote" || r.TLS==nil || !clientPinned(*r.TLS,pin) || r.Header.Get("Origin")!="" {
   http.Error(w,"authenticated remote authority required",403);return
  }
  mux.ServeHTTP(w,r)
 })
}
func remoteGPUAll(w http.ResponseWriter,r *http.Request) {
 if r.Method!=http.MethodPost {w.Header().Set("Allow","POST");http.Error(w,"POST required",405);return}
 media,_,err:=mime.ParseMediaType(r.Header.Get("Content-Type"))
 if err!=nil || media!="application/json" {http.Error(w,"JSON required",415);return}
 var req struct{Enabled *bool `json:"enabled"`}
 d:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096));d.DisallowUnknownFields()
 if d.Decode(&req)!=nil || req.Enabled==nil || d.Decode(new(any))!=io.EOF {http.Error(w,"invalid permission request",400);return}
 gpuPermissions.setAll(*req.Enabled)
 writeGPUStatus(w)
}
func startRemoteGPU() error {
 if *flagGPUAuthority!="remote" {return nil}
 cert,err:=tls.LoadX509KeyPair(*flagGPUAdminCert,*flagGPUAdminKey)
 if err!=nil{return err}
 pem,err:=os.ReadFile(*flagGPUAdminCA)
 if err!=nil{return err}
 ca:=x509.NewCertPool()
 if !ca.AppendCertsFromPEM(pem){return fmt.Errorf("invalid client CA")}
 pin,err:=hex.DecodeString(*flagGPUAdminPin)
 if err!=nil || len(pin)!=sha256.Size{return fmt.Errorf("invalid client fingerprint")}
 l,err:=net.Listen("tcp",*flagGPUAdminListen)
 if err!=nil{return err}
 srv:=&http.Server{Handler:remoteGPUHandler(pin),TLSConfig:remoteTLS(cert,ca,pin),
  ReadHeaderTimeout:5*time.Second,ReadTimeout:10*time.Second,WriteTimeout:10*time.Second,IdleTimeout:30*time.Second}
 log.Printf("remote GPU control at %s (mutual TLS)",l.Addr())
 go func(){if err:=srv.ServeTLS(l,"","");err!=nil && err!=http.ErrServerClosed {log.Fatal(err)}}()
 return nil
}
