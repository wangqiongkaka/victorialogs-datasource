package plugin

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"strings"
)

// decodeVictoriaLogsJSONBody returns JSON bytes suitable for json.Unmarshal.
// Some VictoriaLogs / proxy setups return gzip-compressed JSON without (or before) stripping Content-Encoding;
// the first byte is often 0x1f (gzip magic), which otherwise breaks JSON parsing.
func decodeVictoriaLogsJSONBody(contentEncoding string, body []byte) ([]byte, error) {
	if len(body) == 0 {
		return body, nil
	}
	ce := strings.ToLower(strings.TrimSpace(contentEncoding))

	if isGzipEncodedBody(ce, body) {
		out, err := gunzipBody(body)
		if err != nil {
			return nil, fmt.Errorf("gunzip response: %w", err)
		}
		return out, nil
	}
	return body, nil
}

func isGzipEncodedBody(contentEncoding string, body []byte) bool {
	if strings.Contains(contentEncoding, "gzip") {
		return true
	}
	// Magic when header is missing or wrong (common behind some CDNs / reverse proxies).
	return len(body) >= 2 && body[0] == 0x1f && body[1] == 0x8b
}

func gunzipBody(body []byte) ([]byte, error) {
	r, err := gzip.NewReader(bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	defer r.Close()
	return io.ReadAll(r)
}
