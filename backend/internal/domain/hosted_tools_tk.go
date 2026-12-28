package domain

// HostedToolsConfig configures gateway server-side hosted tool & MCP injection
// for an individual API key (Meta-Harness Option 2 / TKDEV-T13).
//
// When enabled on an eligible key, plain /v1/chat/completions or /v1/responses
// requests without client-supplied tools automatically receive the configured
// read-only hosted tools and execute a bounded server-side tool loop in the
// gateway before returning the final answer.
type HostedToolsConfig struct {
	Enabled           bool     `json:"enabled"`
	Tools             []string `json:"tools,omitempty"`
	MaxSteps          int      `json:"max_steps,omitempty"`
	IncludeTrace      bool     `json:"include_trace,omitempty"`
	BillingMode       string   `json:"billing_mode,omitempty"`
	MaxToolCostPerReq float64  `json:"max_tool_cost_per_req,omitempty"`
}
