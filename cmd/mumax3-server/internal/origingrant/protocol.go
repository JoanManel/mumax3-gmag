package origingrant

// Wire types for the protected origin's authenticated JSON protocol.
// Worker identity is determined by the credential at the origin.
type ClaimRequest struct {
 OriginID, OperationID, GPU string
}
type TerminalRequest struct {
 OriginID, OperationID, GPU string
 ExitStatus *int
 Evidence *TerminalEvidence
}
type Reply struct {
 OriginID string
 Found bool
 Record *Record
}
