package peertransport

import (
 "encoding/pem"
 "net/http"
 "net/http/httptest"
 "strings"
 "sync/atomic"
 "testing"
 "time"
)

func TestStrictTransport(t *testing.T){
 if _,_,e:=New("192.0.2.1:12345",nil);e==nil{t.Fatal("nonloopback plaintext accepted")}
 if _,_,e:=New("localhost:12345",nil);e==nil{t.Fatal("nonliteral address accepted")}
 if _,_,e:=New("127.0.0.1:12345",[]byte("not PEM"));e==nil{t.Fatal("invalid CA downgraded")}
 var count atomic.Int32
 server:=httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter,r *http.Request){count.Add(1);w.WriteHeader(200)}))
 defer server.Close()
 ca:=pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:server.Certificate().Raw})
 addr:=strings.TrimPrefix(server.URL,"https://")
 scheme,tr,e:=New(addr,ca);if e!=nil{t.Fatal(e)}
 defer tr.CloseIdleConnections()
 if scheme!="https"||tr.TLSClientConfig.InsecureSkipVerify||tr.TLSClientConfig.ServerName!="127.0.0.1"{t.Fatal("invalid TLS settings")}
 req,e:=http.NewRequest("POST",scheme+"://"+addr,nil);if e!=nil{t.Fatal(e)}
 req.Header.Set("Authorization","Bearer fixture")
 resp,e:=Client(tr,2*time.Second).Do(req);if e!=nil{t.Fatal(e)}
 _ = resp.Body.Close()
 if count.Load()!=1||resp.StatusCode!=200{t.Fatal(count.Load(),resp.StatusCode)}
 // Same trust but an explicitly incorrect IP name cannot reach the handler.
 wrong:=tr.Clone()
 wrong.TLSClientConfig.ServerName="192.0.2.1"
 defer wrong.CloseIdleConnections()
 req,e=http.NewRequest("POST",scheme+"://"+addr,nil);if e!=nil{t.Fatal(e)}
 req.Header.Set("Authorization","Bearer fixture")
 if resp,e=Client(wrong,2*time.Second).Do(req);e==nil{_ = resp.Body.Close();t.Fatal("wrong IP accepted")}
 if count.Load()!=1{t.Fatal("application request reached wrong-identity TLS server")}
}
