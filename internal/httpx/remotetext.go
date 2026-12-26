package httpx

import (
	"errors"
	"net/url"
	"strings"
)

// quotingErrors are the net/http and net/textproto errors that quote what the
// server sent, by the text in front of the quote. They have no exported types.
var quotingErrors = []string{
	"malformed HTTP response",
	"malformed HTTP status code",
	"malformed HTTP version",
	"malformed MIME header",
	"bad Content-Length",
	"unsupported transfer encoding",
	"too many transfer encodings",
	"invalid Trailer key",
	"bad trailer key",
	"failed to parse Location header",
}

// WithoutRemoteText renders an HTTP client error without the part of the
// server's answer Go quotes when it cannot parse it.
//
// A check's message is readable by everybody who may read heartbeats and goes
// into the webhook payload. Pointed at an internal service that is not HTTP, a
// check would otherwise deliver the first line of whatever that service says.
func WithoutRemoteText(err error) string {
	msg := err.Error()
	// Only the cause is searched: the URL in front of it is the operator's.
	cause := msg
	var ue *url.Error
	if errors.As(err, &ue) && ue.Err != nil {
		cause = ue.Err.Error()
	}
	for _, q := range quotingErrors {
		if i := strings.Index(cause, q); i >= 0 {
			return strings.TrimSuffix(msg, cause) + cause[:i+len(q)]
		}
	}
	return msg
}
