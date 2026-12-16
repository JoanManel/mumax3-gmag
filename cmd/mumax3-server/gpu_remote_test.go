package main

import (
 "crypto/ecdsa"
 "crypto/elliptic"
 "crypto/rand"
 "crypto/sha256"
 "crypto/tls"
 "crypto/x509"
 "crypto/x509/pkix"
 "io"
 "math/big"
 "net"
 "net/http"
 "net/http/httptest"
 "strings"
 "testing"
 "time"
)

func testKey(t *testing.T)*ecdsa.PrivateKey {
 t.Helper();k,e:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if e!=nil{t.Fatal(e)};return k
}
func testCert(t *testing.T,template,parent *x509.Certificate,key,parentKey *ecdsa.PrivateKey) tls.Certificate {
 t.Helper();der,e:=x509.CreateCertificate(rand.Reader,template,parent,&key.PublicKey,parentKey);if e!=nil{t.Fatal(e)}
 return tls.Certificate{Certificate:[][]byte{der},PrivateKey:key}
}
func TestRemoteGPUAuthority(t *testing.T) {
 oldMode,oldAuth,oldUUIDs,oldKey:=*flagGPUMode,*flagGPUAuthority,gpuUUIDs,managedGPUKey
 defer func(){*flagGPUMode=oldMode;*flagGPUAuthority=oldAuth;gpuUUIDs=oldUUIDs;managedGPUKey=oldKey;gpuPermissions.init(0,false)}()
 *flagGPUMode="managed";*flagGPUAuthority="remote";managedGPUKey=strings.Repeat("x",32)
 gpuUUIDs=[]string{"GPU-test-a","GPU-test-b"};gpuPermissions.init(2,false)
 caKey:=testKey(t)
 now:=time.Now()
 caT:=&x509.Certificate{SerialNumber:big.NewInt(1),Subject:pkix.Name{CommonName:"test CA"},NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),IsCA:true,BasicConstraintsValid:true,KeyUsage:x509.KeyUsageCertSign}
 caCert:=testCert(t,caT,caT,caKey,caKey)
 ca,e:=x509.ParseCertificate(caCert.Certificate[0]);if e!=nil{t.Fatal(e)}
 pool:=x509.NewCertPool();pool.AddCert(ca)
 leaf:=func(serial int64,usage x509.ExtKeyUsage)tls.Certificate {
  k:=testKey(t)
  tm:=&x509.Certificate{SerialNumber:big.NewInt(serial),NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{usage},IPAddresses:[]net.IP{net.ParseIP("127.0.0.1")}}
  return testCert(t,tm,ca,k,caKey)
 }
 server,admin,other:=leaf(2,x509.ExtKeyUsageServerAuth),leaf(3,x509.ExtKeyUsageClientAuth),leaf(4,x509.ExtKeyUsageClientAuth)
 pin:=sha256.Sum256(admin.Certificate[0])
 srv:=httptest.NewUnstartedServer(remoteGPUHandler(pin[:]))
 srv.TLS=remoteTLS(server,pool,pin[:])
 srv.StartTLS();defer srv.Close()
 mkClient:=func(certs ...tls.Certificate)*http.Client{
  return &http.Client{Timeout:2*time.Second,Transport:&http.Transport{TLSClientConfig:&tls.Config{MinVersion:tls.VersionTLS13,RootCAs:pool,Certificates:certs}}}
 }
 call:=func(c *http.Client,path,body string)(int,error){
  r,e:=c.Post(srv.URL+path,"application/json",strings.NewReader(body));if e!=nil{return 0,e};defer r.Body.Close();io.Copy(io.Discard,r.Body);return r.StatusCode,nil
 }
 if _,e:=call(mkClient(),"/gpu-control/all",`{"enabled":true}`);e==nil{t.Fatal("missing certificate accepted")}
 if _,e:=call(mkClient(other),"/gpu-control/all",`{"enabled":true}`);e==nil{t.Fatal("other valid CA certificate accepted")}
 if gpuPermissions.snapshot()[0].Enabled {t.Fatal("unauthorized mutation")}
 local:=httptest.NewRequest("POST","http://localhost:35360/gpu-control/permission",strings.NewReader(`{"uuid":"GPU-test-a","enabled":true}`))
 local.RemoteAddr="127.0.0.1:1234";local.Header.Set("Authorization","Bearer "+managedGPUKey);local.Header.Set("Content-Type","application/json")
 w:=httptest.NewRecorder();gpuPermissionHTTP(w,local);if w.Code!=403{t.Fatal("local control accepted")}
 c:=mkClient(admin)
 if code,e:=call(c,"/gpu-control/permission",`{"uuid":"GPU-test-a","enabled":true}`);e!=nil||code!=200{t.Fatal(code,e)}
 if !gpuPermissions.begin(0) || gpuPermissions.begin(1){t.Fatal("individual control failed")}
 if code,e:=call(c,"/gpu-control/all",`{"enabled":false}`);e!=nil||code!=200{t.Fatal(code,e)}
 s:=gpuPermissions.snapshot()
 if s[0].Enabled || !s[0].Busy || s[1].Enabled {t.Fatal("disable did not preserve running job",s)}
 gpuPermissions.finish(0)
 if gpuPermissions.begin(0){t.Fatal("veto not retained")}
 if code,e:=call(c,"/gpu-control/all",`{"enabled":true,"extra":1}`);e!=nil||code!=400{t.Fatal(code,e)}
 if code,e:=call(c,"/gpu-control/all",`{"enabled":true}`);e!=nil||code!=200{t.Fatal(code,e)}
 if !gpuPermissions.begin(0)||!gpuPermissions.begin(1){t.Fatal("enable all failed")}
}
func TestGPUHardware(t *testing.T) {
 got:=parseGPUInfo("GPU-test-b, Example GPU, 8192\nGPU-other, Not configured, 4096\n",[]string{"GPU-test-b"})
 if len(got)!=1||got[0].Model!="Example GPU"||got[0].MemoryMiB!=8192{t.Fatal(got)}
}
