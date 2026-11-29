package common

import (
	"io"

	"github.com/QuantumNous/new-api/common"
)

// NewOutboundJSONBodySized is NewOutboundJSONBody plus the size and replay
// function this deployment's upstream timing audit records on RelayInfo.
func NewOutboundJSONBodySized(data []byte) (body common.ReplayableBody, size int64, getBody func() (io.ReadCloser, error), closer io.Closer, err error) {
	body, closer, err = NewOutboundJSONBody(data)
	if err != nil {
		return nil, 0, nil, nil, err
	}
	return body, body.Size(), body.NewReader, closer, nil
}
