// Package claimrpc performs one durably admitted legacy claim. No scheduler
// loop, retries, remote cancellation or reconciliation are implemented here.
package claimrpc

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode"

	"github.com/mumax/3/cmd/mumax3-server/internal/gpucontrol"
)

const maxReply = 16 * 1024

type Result struct {
	Token gpucontrol.Token
	Outcome gpucontrol.Outcome
	JobID string
}

// An observed grant is launchable only if Claim returns nil error and Granted.
// In particular an error committing a reply MUST NOT authorize a launch.
type Client struct {
	manager *gpucontrol.DurableManager
	timeout time.Duration
}

func New(manager *gpucontrol.DurableManager, timeout time.Duration) (*Client,error) {
	if manager==nil||timeout<=0{return nil,errors.New("manager and positive deadline required")}
	return &Client{manager:manager,timeout:timeout},nil
}

func addressOK(addr string) bool {
	host,port,err:=net.SplitHostPort(addr)
	if err!=nil||host==""||strings.ContainsAny(host,"/%?#@\\")||strings.IndexFunc(host,unicode.IsSpace)>=0||strings.IndexFunc(host,unicode.IsControl)>=0{return false}
	n,err:=strconv.Atoi(port)
	return err==nil&&n>0&&n<=65535&&strconv.Itoa(n)==port
}

func validJob(peer,id string) bool {
	if !strings.HasPrefix(id,peer+"/")||strings.ContainsAny(id,"\\?#%")||strings.IndexFunc(id,unicode.IsControl)>=0{return false}
	rel:=strings.TrimPrefix(id,peer+"/")
	parts:=strings.Split(rel,"/")
	if len(parts)<2||!strings.HasSuffix(rel,".mx3"){return false}
	for _,p:=range parts{
		if p==""||p=="."||p==".."||strings.TrimSpace(p)!=p{return false}
	}
	return true
}

// Claim's successful BeginClaim commit is the dispatch acceptance point.
// Disable may occur between acceptance and transport entry; the attempt is
// already in flight logically. Do not retry on ambiguity or persistence failure.
func (c *Client) Claim(ctx context.Context, uuid,peer,node string) (Result,error) {
	var r Result
	if !addressOK(peer)||!addressOK(node){return r,errors.New("invalid peer or node address")}
	if err:=ctx.Err();err!=nil{return r,err}
	u:=url.URL{Scheme:"http",Host:peer,Path:"/do/GiveJob/"+node}
	req,err:=http.NewRequestWithContext(ctx,http.MethodPost,u.String(),nil)
	if err!=nil{return r,err}
	r.Token,err=c.manager.BeginClaim(uuid,peer)
	if err!=nil{return r,err}
	if err=ctx.Err();err!=nil{
		r.Outcome=gpucontrol.NoGrant
		return r,errors.Join(err,c.manager.ResolveClaim(r.Token,r.Outcome,""))
	}
	// The upstream path handler accepts POST. A fresh, non-reused connection
	// avoids transport retries of a mutating legacy operation. No redirects.
	transport:=&http.Transport{DisableKeepAlives:true,Proxy:nil}
	defer transport.CloseIdleConnections()
	client:=http.Client{Transport:transport,Timeout:c.timeout,CheckRedirect:func(*http.Request,[]*http.Request)error{return http.ErrUseLastResponse}}
	r.Outcome,r.JobID,err=call(&client,req,peer)
	persistErr:=c.manager.ResolveClaim(r.Token,r.Outcome,r.JobID)
	return r,errors.Join(err,persistErr)
}

func call(client *http.Client,req *http.Request,peer string)(gpucontrol.Outcome,string,error){
	resp,err:=client.Do(req)
	if err!=nil{return gpucontrol.Ambiguous,"",err}
	defer resp.Body.Close()
	if resp.StatusCode!=http.StatusOK{return gpucontrol.Ambiguous,"",fmt.Errorf("legacy claim HTTP %d",resp.StatusCode)}
	// HTTP close-delimited bodies cannot distinguish normal EOF from a lost
	// connection. Require explicit framing for both empty and granted replies.
	if resp.ContentLength<0&&len(resp.TransferEncoding)==0{return gpucontrol.Ambiguous,"",errors.New("unframed legacy reply")}
	body,err:=io.ReadAll(io.LimitReader(resp.Body,maxReply+1))
	if err!=nil{return gpucontrol.Ambiguous,"",err}
	if len(body)>maxReply{return gpucontrol.Ambiguous,"",errors.New("legacy reply too large")}
	id:=string(body)
	if id==""{return gpucontrol.NoGrant,"",nil}
	if !validJob(peer,id){return gpucontrol.Ambiguous,"",errors.New("invalid or unsupported legacy job identifier")}
	return gpucontrol.Granted,id,nil
}
