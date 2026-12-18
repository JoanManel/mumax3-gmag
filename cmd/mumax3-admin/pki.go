package main

import (
 "crypto/ecdsa"
 "crypto/elliptic"
 "crypto/rand"
 "crypto/sha256"
 "crypto/tls"
 "crypto/x509"
 "crypto/x509/pkix"
 "encoding/pem"
 "flag"
 "fmt"
 "io"
 "math/big"
 "net"
 "os"
 "path/filepath"
 "time"
)

// PKI commands deliberately require a new directory per issuance. No key is
// placed in the repository or overwritten; the operator controls deployment.
func runPKI(args []string,out io.Writer) error {
 if len(args)==0 {return fmt.Errorf("usage: mumax3-admin pki init|issue -h")}
 fs:=flag.NewFlagSet("pki "+args[0],flag.ContinueOnError);fs.SetOutput(out)
 switch args[0] {
 case "init":
  dir:=fs.String("dir","","new CA directory")
  days:=fs.Int("days",1825,"CA validity in days")
  if err:=fs.Parse(args[1:]);err!=nil {if err==flag.ErrHelp{return nil};return err}
  if fs.NArg()!=0||*dir==""||*days<1||*days>3650{return fmt.Errorf("specify a new CA directory and valid days (1–3650)")}
  if err:=initCA(*dir,*days);err!=nil{return err}
  fmt.Fprintln(out,"CA created. Keep ca.key private and offline.")
 case "issue":
  ca:=fs.String("ca-dir","","CA directory")
  dir:=fs.String("out","","new certificate directory")
  role:=fs.String("role","","admin or node")
  ip:=fs.String("ip","","node IP address (required for node certificates)")
  days:=fs.Int("days",90,"certificate validity in days")
  if err:=fs.Parse(args[1:]);err!=nil {if err==flag.ErrHelp{return nil};return err}
  if fs.NArg()!=0||*ca==""||*dir==""||*days<1||*days>365{return fmt.Errorf("specify CA directory, new output directory and valid days (1–365)")}
  pin,err:=issueCertificate(*ca,*dir,*role,*ip,*days)
  if err!=nil{return err}
  fmt.Fprintf(out,"Certificate created: %s.pem\nSHA256 fingerprint: %x\n",*role,pin)
 default:return fmt.Errorf("unknown PKI command %q",args[0])
 }
 return nil
}
func serialNumber()(*big.Int,error) {
 // Positive, nonzero 128-bit random certificate serial.
 for {s,err:=rand.Int(rand.Reader,new(big.Int).Lsh(big.NewInt(1),128));if err!=nil{return nil,err};if s.Sign()>0{return s,nil}}
}
func newKey()(*ecdsa.PrivateKey,error){return ecdsa.GenerateKey(elliptic.P256(),rand.Reader)}
func keyPEM(key *ecdsa.PrivateKey)([]byte,error) {
 b,err:=x509.MarshalPKCS8PrivateKey(key);if err!=nil{return nil,err}
 return pem.EncodeToMemory(&pem.Block{Type:"PRIVATE KEY",Bytes:b}),nil
}
func certificatePEM(der []byte)[]byte{return pem.EncodeToMemory(&pem.Block{Type:"CERTIFICATE",Bytes:der})}
func writeNewDirectory(dir string,files map[string][]byte)error{
 // Require the directory itself not to exist, including symlinks.
 if err:=os.Mkdir(dir,0700);err!=nil{return err}
 for name,contents:=range files {
  f,err:=os.OpenFile(filepath.Join(dir,name),os.O_WRONLY|os.O_CREATE|os.O_EXCL,0600)
  if err!=nil{return err}
  _,err=f.Write(contents);closeErr:=f.Close()
  if err!=nil{return err};if closeErr!=nil{return closeErr}
 }
 return nil
}
func initCA(dir string,days int)error{
 key,err:=newKey();if err!=nil{return err}
 serial,err:=serialNumber();if err!=nil{return err}
 now:=time.Now()
 ca:=&x509.Certificate{SerialNumber:serial,Subject:pkix.Name{CommonName:"MuMax administration CA"},NotBefore:now.Add(-5*time.Minute),NotAfter:now.AddDate(0,0,days),IsCA:true,BasicConstraintsValid:true,MaxPathLenZero:true,KeyUsage:x509.KeyUsageCertSign|x509.KeyUsageCRLSign}
 der,err:=x509.CreateCertificate(rand.Reader,ca,ca,&key.PublicKey,key);if err!=nil{return err}
 k,err:=keyPEM(key);if err!=nil{return err}
 return writeNewDirectory(dir,map[string][]byte{"ca.pem":certificatePEM(der),"ca.key":k})
}
func issueCertificate(caDir,out,role,ip string,days int)([32]byte,error){
 var zero [32]byte
 if role!="admin" && role!="node"{return zero,fmt.Errorf("role must be admin or node")}
 address:=net.ParseIP(ip)
 if (role=="node" && address==nil) || (role=="admin" && ip!=""){return zero,fmt.Errorf("node requires an IP; admin does not accept an IP")}
 caPEM,err:=os.ReadFile(filepath.Join(caDir,"ca.pem"));if err!=nil{return zero,err}
 pair,err:=tls.LoadX509KeyPair(filepath.Join(caDir,"ca.pem"),filepath.Join(caDir,"ca.key"));if err!=nil{return zero,err}
 ca,err:=x509.ParseCertificate(pair.Certificate[0]);if err!=nil{return zero,err}
 now:=time.Now();notAfter:=now.AddDate(0,0,days)
 if !ca.IsCA || ca.KeyUsage&x509.KeyUsageCertSign==0 || now.Before(ca.NotBefore) || !now.Before(ca.NotAfter) || notAfter.After(ca.NotAfter){return zero,fmt.Errorf("CA invalid or validity too short")}
 key,err:=newKey();if err!=nil{return zero,err}
 serial,err:=serialNumber();if err!=nil{return zero,err}
 cert:=&x509.Certificate{SerialNumber:serial,Subject:pkix.Name{CommonName:"MuMax administrator"},NotBefore:now.Add(-5*time.Minute),NotAfter:notAfter,BasicConstraintsValid:true,KeyUsage:x509.KeyUsageDigitalSignature,ExtKeyUsage:[]x509.ExtKeyUsage{x509.ExtKeyUsageClientAuth}}
 if role=="node" {cert.Subject.CommonName="MuMax compute node";cert.IPAddresses=[]net.IP{address};cert.ExtKeyUsage=[]x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth}}
 der,err:=x509.CreateCertificate(rand.Reader,cert,ca,&key.PublicKey,pair.PrivateKey);if err!=nil{return zero,err}
 k,err:=keyPEM(key);if err!=nil{return zero,err}
 if err=writeNewDirectory(out,map[string][]byte{role+".pem":certificatePEM(der),role+".key":k,"ca.pem":caPEM});err!=nil{return zero,err}
 return sha256.Sum256(der),nil
}
