// Copyright 2025 The Envoy XDS Controller Authors.
//
// Licensed under the Apache License, Version 2.0 (the "License");
// you may not use this file except in compliance with the License.
// You may obtain a copy of the License at
//
//     http://www.apache.org/licenses/LICENSE-2.0
//
// Unless required by applicable law or agreed to in writing, software
// distributed under the License is distributed on an "AS IS" BASIS,
// WITHOUT WARRANTIES OR CONDITIONS OF ANY KIND, either express or implied.
// See the License for the specific language governing permissions and
// limitations under the License.

package lds

import (
	"encoding/json"
	"testing"

	tracev3 "github.com/envoyproxy/go-control-plane/envoy/config/trace/v3"
	hcm "github.com/envoyproxy/go-control-plane/envoy/extensions/filters/network/http_connection_manager/v3"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	hcmtypes "github.com/tentens-tech/xds-controller/pkg/xds/types/hcm"
)

// earlyHeaderMutationAndOTelSamplerSpec mirrors how these fields arrive on a Route CR: a
// early_header_mutation_extensions entry whose typed_config is a HeaderMutation, and a tracing
// provider whose OpenTelemetryConfig carries an AlwaysOnSamplerConfig sampler.
const earlyHeaderMutationAndOTelSamplerSpec = `{
	"listener_refs": ["https"],
	"rds": {},
	"early_header_mutation_extensions": [{
		"name": "envoy.http.early_header_mutation.header_mutation",
		"typed_config": {
			"@type": "type.googleapis.com/envoy.extensions.http.early_header_mutation.header_mutation.v3.HeaderMutation",
			"mutations": [
				{"remove": "x-client-trace-id"},
				{"append": {"header": {"key": "x-client-trace-id", "value": "%CEL(request.headers['traceparent'])%"}, "append_action": "OVERWRITE_IF_EXISTS_OR_ADD", "keep_empty_value": false}}
			]
		}
	}],
	"tracing": {
		"client_sampling": {"value": 100},
		"random_sampling": {"value": 0.1},
		"provider": {
			"name": "envoy.tracers.opentelemetry",
			"typed_config": {
				"@type": "type.googleapis.com/envoy.config.trace.v3.OpenTelemetryConfig",
				"grpc_service": {"envoy_grpc": {"cluster_name": "otelcol"}},
				"service_name": "envoy",
				"sampler": {
					"name": "envoy.tracers.opentelemetry.samplers.always_on",
					"typed_config": {"@type": "type.googleapis.com/envoy.extensions.tracers.opentelemetry.samplers.v3.AlwaysOnSamplerConfig"}
				}
			}
		}
	}
}`

func TestPrepareFilters_ResolvesEarlyHeaderMutationAndOTelSampler(t *testing.T) {
	r := chainRoute("rum", t0, nil)
	r.Spec.Rds = &hcmtypes.Rds{}

	require.NoError(t, json.Unmarshal([]byte(earlyHeaderMutationAndOTelSamplerSpec), &r.Spec.Route))
	// Guards against a vacuous pass: if the JSON above stops landing on the right field, this
	// fails loudly instead of silently testing an HCM with no early_header_mutation_extensions.
	require.Len(t, r.Spec.EarlyHeaderMutationExtensions, 1)

	filters, err := prepareFilters(r, false)
	require.NoError(t, err)

	h := &hcm.HttpConnectionManager{}
	require.NoError(t, filters[0].GetTypedConfig().UnmarshalTo(h))

	require.Len(t, h.GetEarlyHeaderMutationExtensions(), 1)
	assert.Equal(t,
		"type.googleapis.com/envoy.extensions.http.early_header_mutation.header_mutation.v3.HeaderMutation",
		h.GetEarlyHeaderMutationExtensions()[0].GetTypedConfig().GetTypeUrl(),
	)

	otelConfig := &tracev3.OpenTelemetryConfig{}
	require.NoError(t, h.GetTracing().GetProvider().GetTypedConfig().UnmarshalTo(otelConfig))
	assert.Equal(t,
		"type.googleapis.com/envoy.extensions.tracers.opentelemetry.samplers.v3.AlwaysOnSamplerConfig",
		otelConfig.GetSampler().GetTypedConfig().GetTypeUrl(),
	)

	assert.InDelta(t, float64(100), h.GetTracing().GetClientSampling().GetValue(), 0)
}
