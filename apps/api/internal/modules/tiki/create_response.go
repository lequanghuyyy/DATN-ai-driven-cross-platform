package tiki

import (
	"encoding/json"
	"fmt"
	"regexp"
	"strings"
)

var responseIDPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// Retain only response metadata and allowlisted codes, never remote bodies or credentials.
type createResponseInfo struct {
	HTTPStatus int    `json:"http_status"`
	RequestID  string `json:"response_request_id,omitempty"`
	ErrorCode  string `json:"safe_error_code,omitempty"`
}

func (r createResponseInfo) rejected() bool {
	switch r.HTTPStatus {
	case 400, 401, 403, 404, 422:
		return true
	}
	return false
}

func createResponseErrorCode(status int, raw []byte) string {
	if status == 400 || status == 422 {
		var body struct {
			Errors []string `json:"errors"`
		}
		if json.Unmarshal(raw, &body) == nil {
			for _, message := range body.Errors {
				message = strings.ToLower(message)
				for _, field := range []string{"brand", "sku", "image", "media", "certificate", "document", "category", "attribute"} {
					if strings.Contains(message, field) {
						return "TIKI_CREATE_" + strings.ToUpper(field) + "_REJECTED"
					}
				}
			}
		}
	}
	return fmt.Sprintf("TIKI_HTTP_%d", status)
}
