package main

import (
 "crypto/ecdsa"
 "crypto/elliptic"
 "crypto/rand"
 "crypto/x509"
 "crypto/x509/pkix"
 "encoding/json"
 "encoding/pem"
 "math/big"
 "net"
 "net/http"
 "os"
 "os/exec"
 "path/filepath"
 "strings"
 "testing"
 "time"

 "github.com/mumax/3/cmd/mumax3-server/internal/peertransport"
 "github.com/mumax/3/cmd/mumax3-server/internal/protectedworker"
)

func testCertificates(t *testing.T,ip net.IP)(caPath,certPath,keyPath string){
 t.Helper()
 dir:=t.TempDir()
 caKey,e:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if e!=nil{t.Fatal(e)}
 now:=time.Now()
 ca:=&x509.Certificate{SerialNumber:big.NewInt(1),Subject:pkix.Name{CommonName:"synthetic test CA"},NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),IsCA:true,BasicConstraintsValid:true,KeyUsage:x509.KeyUsageCertSign|x509.KeyUsageCRLSign}
 caDER,e:=x509.CreateCertificate(rand.Reader,ca,ca,&caKey.PublicKey,caKey);if e!=nil{t.Fatal(e)}
 ca,e=x509.ParseCertificate(caDER);if e!=nil{t.Fatal(e)}
 key,e:=ecdsa.GenerateKey(elliptic.P256(),rand.Reader);if e!=nil{t.Fatal(e)}
 leaf:=&x509.Certificate{SerialNumber:big.NewInt(2),Subject:pkix.Name{CommonName:"synthetic TLS origin"},NotBefore:now.Add(-time.Hour),NotAfter:now.Add(time.Hour),IPAddresses:[]net.IP{ip},KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
 der,e:=x509.CreateCertificate(rand.Reader,leaf,ca,&key.PublicKey,caKey);if e!=nil{t.Fatal(e)}
 keyDER,e:=x509.MarshalPKCS8PrivateKey(key);if e!=nil{t.Fatal(e)}
 write:=func(name,typ string,data []byte)string{
  t.Helper()
  path:=filepath.Join(dir,name)
  if e:=os.WriteFile(path,pem.EncodeToMemory(&pem.Block{Type:typ,Bytes:data}),0600);e!=nil{t.Fatal(e)}
  return path
 }
 return write("ca.pem","CERTIFICATE",caDER),write("origin.pem","CERTIFICATE",der),write("origin-key.pem","PRIVATE KEY",keyDER)
}

func TestHostedTLSOriginWorker(t *testing.T){
 server,mock:=hostedBinaries(t)
 root,private:=t.TempDir(),t.TempDir()
 writeJob(t,root,"a.mx3")
 db:=filepath.Join(private,"origin.sqlite3")
 creds:=filepath.Join(private,"credentials.json")
 b,e:=json.Marshal(originCredentials{Admin:testAdmin,Workers:map[string]string{"worker-a":testWorker}})
 if e!=nil{t.Fatal(e)}
 if e=os.WriteFile(creds,b,0600);e!=nil{t.Fatal(e)}
 caPath,cert,key:=testCertificates(t,net.ParseIP("127.0.0.1"))
 ca,e:=peertransport.ReadCA(caPath);if e!=nil{t.Fatal(e)}
 addr:="127.0.0.1:"+freePort(t)
 args:=func(cert,key string)[]string{return []string{"-jobs-root",root,"-listen-only","-l",addr,"-protected-origin",db,"-protected-origin-credentials",creds,"-protected-origin-init","-protected-origin-cert",cert,"-protected-origin-key",key}}
 _,wrongCert,wrongKey:=testCertificates(t,net.ParseIP("192.0.2.1"))
 bad:=exec.Command(server,args(wrongCert,wrongKey)...);bad.Dir=t.TempDir()
 if out,e:=bad.CombinedOutput();e==nil{t.Fatal("wrong IP certificate startup succeeded",string(out))}
 if _,e=os.Stat(db);!os.IsNotExist(e){t.Fatal("invalid TLS initialized DB",e)}
 logfile:=filepath.Join(private,"origin.log")
 f,e:=os.Create(logfile);if e!=nil{t.Fatal(e)}
 config:=filepath.Join(private,"server.json")
 raw,e:=json.Marshal(map[string]any{"Role":"protected-origin","JobsRoot":root,"Database":db,"Credentials":creds,"Listen":addr,"ListenOnly":true,"Certificate":cert,"Key":key,"Scan":"127.0.0.1"})
 if e!=nil{_ = f.Close();t.Fatal(e)}
 if e=os.WriteFile(config,raw,0600);e!=nil{_ = f.Close();t.Fatal(e)}
 cmd:=exec.Command(server,"-server-config",config,"-protected-origin-init");cmd.Dir=t.TempDir();cmd.Stdout=f;cmd.Stderr=f
 if e=cmd.Start();e!=nil{_ = f.Close();t.Fatal(e)}
 _ = f.Close()
 t.Cleanup(func(){_ = cmd.Process.Kill();_ = cmd.Wait();if t.Failed(){b,_:=os.ReadFile(logfile);t.Log(string(b))}})
 status:=func(trust []byte)(string,error){
  scheme,tr,e:=peertransport.New(addr,trust);if e!=nil{return "",e};defer tr.CloseIdleConnections()
  r,e:=http.NewRequest("POST",scheme+"://"+addr+"/gmag/v1/status",nil);if e!=nil{return "",e}
  // Never send a credential when testing plaintext against the TLS listener.
  if scheme=="https"{r.Header.Set("Authorization","Bearer "+testWorker)}
  resp,e:=peertransport.Client(tr,2*time.Second).Do(r);if e!=nil{return "",e};defer resp.Body.Close()
  if resp.StatusCode!=200{return "",nil}
  var reply originReply
  e=json.NewDecoder(resp.Body).Decode(&reply)
  return reply.OriginID,e
 }
 var id string
 eventually(t,"actual TLS origin startup",15*time.Second,func()bool{
  v,e:=status(ca);id=v;return e==nil&&id!=""
 })
 otherCA,_,_:=testCertificates(t,net.ParseIP("127.0.0.1"))
 other,e:=peertransport.ReadCA(otherCA);if e!=nil{t.Fatal(e)}
 if got,e:=status(other);e==nil||got!=""{t.Fatal("unknown CA accepted",got,e)}
 if got,_:=status(nil);got!=""{t.Fatal("plaintext accepted")}
 m,binding,cfg:=hostedWorker(t,addr,id,mock,"",0)
 cfg.CAPEM=ca
 cfg.Contain=canTestContainment()
 cfg.CgroupRoot=os.Getenv("GMAG_CGROUP_TEST_ROOT")
 result,e:=protectedworker.RunOnce(m,binding,cfg)
 if e!=nil||!result.Published||result.Released!=cfg.Contain{t.Fatal(result,e)}
 data,e:=os.ReadFile(filepath.Join(root,"user","nested","a.out","mock-result.txt"))
 if e!=nil||!strings.Contains(string(data),"SYNTHETIC TEST ONLY"){t.Fatal(string(data),e)}
 t.Log("verified actual TLS origin and worker: grant, file transport, log, heartbeat, seal and publication")
 if canTestContainment(){
  t.Run("controlled_service_tls",func(t *testing.T){testControlledWorkerService(t,root,addr,id,server,mock,caPath)})
  t.Run("managed_service_tls",func(t *testing.T){testManagedWorkerService(t,root,addr,id,server,mock,caPath)})
 }
}
