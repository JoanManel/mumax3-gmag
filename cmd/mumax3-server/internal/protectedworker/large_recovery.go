package protectedworker

import "time"

const largeEvidenceLog int64=1024*1024*1024
const maximumLargeRecoveryTimeout=2*time.Hour

// A nonzero explicitly configured bulk timeout enables the optional large
// maintenance path. Never silently enlarge a routine observation.
func(c Config) largeRecoveryTimeout()time.Duration{
 if c.BulkTimeout<=0||c.BulkTimeout<c.RequestTimeout{return 0}
 return min(c.BulkTimeout,maximumLargeRecoveryTimeout)
}

// The local HTTP handler may extend only the response deadline of an
// authenticated explicit maintenance request. The operation itself is
// separately bounded by the exact peer's timeout.
func(i *RecoveryInspector) LargeRecoveryTimeout()time.Duration{
 var limit time.Duration
 for _,c:=range i.origins{limit=max(limit,c.largeRecoveryTimeout())}
 return limit
}
