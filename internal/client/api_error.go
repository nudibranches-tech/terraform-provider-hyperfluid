// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"encoding/json"
	"errors"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// apiErr maps the error of an SDK call to ErrNotFound, ErrForbidden, a
// ServerError or an error carrying the API's answer. An error without an answer
// (network, decoding) is returned as it is.
func apiErr(op string, err error) error {
	status, body := answer(err)
	if mapped := statusErr(op, status, body); mapped != nil {
		return mapped
	}
	return err
}

// answer gives the status and body of the error answer err stands for, or 0 when
// the API sent none.
func answer(err error) (int, []byte) {
	var answered *hyperfluid.APIError
	if !errors.As(err, &answered) {
		return 0, nil
	}
	return answered.StatusCode, errorBody(answered.RawBody)
}

// ignoreNotFound treats a 404 as a success: what a delete asked for is gone.
func ignoreNotFound(err error) error {
	if errors.Is(err, ErrNotFound) {
		return nil
	}
	return err
}

// errorBody gives every error answer the shape the spec declares: some of the
// API's error paths send the message as a bare JSON string.
func errorBody(raw []byte) []byte {
	var message string
	if json.Unmarshal(raw, &message) != nil {
		return raw
	}
	body, err := json.Marshal(map[string]string{"message": message})
	if err != nil {
		return raw
	}
	return body
}
