package plugin

import (
	"bytes"
	"compress/gzip"
	"testing"
)

func Test_decodeVictoriaLogsJSONBody_gzipByMagic(t *testing.T) {
	plain := []byte(`{"values":[{"value":"x","hits":1}]}`)
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := decodeVictoriaLogsJSONBody("", buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plain) {
		t.Fatalf("got %q", got)
	}
}

func Test_decodeVictoriaLogsJSONBody_plainJSON(t *testing.T) {
	plain := []byte(`{"values":[]}`)
	got, err := decodeVictoriaLogsJSONBody("", plain)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plain) {
		t.Fatal()
	}
}

func Test_decodeVictoriaLogsJSONBody_contentEncodingGzip(t *testing.T) {
	plain := []byte(`{}`)
	var buf bytes.Buffer
	gw := gzip.NewWriter(&buf)
	if _, err := gw.Write(plain); err != nil {
		t.Fatal(err)
	}
	if err := gw.Close(); err != nil {
		t.Fatal(err)
	}
	got, err := decodeVictoriaLogsJSONBody("gzip", buf.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != string(plain) {
		t.Fatal()
	}
}
