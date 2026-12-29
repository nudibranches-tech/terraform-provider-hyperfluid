// Copyright IBM Corp. 2021, 2025
// SPDX-License-Identifier: MPL-2.0

package client

import (
	"context"

	hyperfluid "github.com/nudibranches-tech/hyperfluid-sdks/go"
)

// CreateConnectorIngestPipeline creates an open-data connector ingest pipeline.
// The result is an ordinary pipeline: it is read, updated and deleted through
// the generic pipeline calls.
func (c *Client) CreateConnectorIngestPipeline(ctx context.Context, body hyperfluid.CreateConnectorIngestRequest) (*hyperfluid.PipelineResponseData, error) {
	out, err := c.api.OpenData().CreateIngestion(ctx, body)
	if err != nil {
		return nil, apiErr("create open data pipeline", err)
	}
	return out, nil
}

// ListOpenDataConnectors returns the connector catalogue: each connector's
// slug and the JSON Schema of its params.
func (c *Client) ListOpenDataConnectors(ctx context.Context) ([]hyperfluid.ConnectorDescriptorResponse, error) {
	out, err := c.api.OpenData().ListConnectors(ctx)
	if err != nil {
		return nil, apiErr("list open data connectors", err)
	}
	return out.Connectors, nil
}
