package lazada

import "testing"

func TestPushSignatureUsesExactBody(t *testing.T) {
	const signature = "5947a5f611222d5f69a68d4cf0a9d0d3c98ec0733ce4211800e585a21c0e11d7"
	if !validPushSignature("key", "secret", []byte("hello"), signature) {
		t.Fatal("valid signature rejected")
	}
	for _, tc := range []struct{ key, secret, body, signature string }{
		{"key", "secret", "hello ", signature},
		{"key", "wrong", "hello", signature},
		{"", "secret", "hello", signature},
		{"key", "secret", "hello", "not-hex"},
	} {
		if validPushSignature(tc.key, tc.secret, []byte(tc.body), tc.signature) {
			t.Fatal("invalid signature accepted")
		}
	}
}
