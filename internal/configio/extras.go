package configio

// MWindow is a maintenance window of an endpoint. Its keys other than start and
// duration go through Extra.
type MWindow struct {
	Name      string         `yaml:"name,omitempty"`
	Start     string         `yaml:"start,omitempty"`
	Duration  string         `yaml:"duration,omitempty"`
	Recurring string         `yaml:"recurring,omitempty"`
	Endpoints []string       `yaml:"endpoints,omitempty"`
	Extra     map[string]any `yaml:",inline"`
}

// ── Tunneling ─────────────────────────────────────────────────────────────

type TunnelingFileDoc struct {
	Tunneling map[string]Tunnel `yaml:"tunneling,omitempty"`
}

type Tunnel struct {
	Type       string `yaml:"type,omitempty"` // only SSH today
	Host       string `yaml:"host"`
	Port       int    `yaml:"port,omitempty"`
	Username   string `yaml:"username"`
	Password   string `yaml:"password,omitempty"`
	PrivateKey string `yaml:"private-key,omitempty"`
}

// ── External endpoints ────────────────────────────────────────────────────

type ExternalEndpointsFileDoc struct {
	ExternalEndpoints []ExternalEndpoint `yaml:"external-endpoints"`
}

type ExternalEndpoint struct {
	Enabled   *bool          `yaml:"enabled,omitempty"`
	Name      string         `yaml:"name"`
	Group     string         `yaml:"group,omitempty"`
	Token     string         `yaml:"token"`
	Alerts    []Alert        `yaml:"alerts,omitempty"`
	Heartbeat *Heartbeat     `yaml:"heartbeat,omitempty"`
	Extra     map[string]any `yaml:",inline"`
}

// Key is what the URL for pushing results contains.
func (e ExternalEndpoint) Key() string { return EndpointKey(e.Group, e.Name) }

type Heartbeat struct {
	Interval string `yaml:"interval"`
}

// ── Suites ────────────────────────────────────────────────────────────────

type SuitesFileDoc struct {
	Suites []Suite `yaml:"suites"`
}

type Suite struct {
	Enabled   *bool          `yaml:"enabled,omitempty"`
	Name      string         `yaml:"name"`
	Group     string         `yaml:"group,omitempty"`
	Interval  string         `yaml:"interval,omitempty"`
	Timeout   string         `yaml:"timeout,omitempty"`
	Context   map[string]any `yaml:"context,omitempty"`
	Endpoints []Endpoint     `yaml:"endpoints"`
	Extra     map[string]any `yaml:",inline"`
}

// ── Endpoint advanced (DNS, SSH, OAuth2, IAP, TLS, badge) ─────────────────

// Extended client options to be spliced into Endpoint.Client via the same
// ClientOpts struct in types.go. We add fields here by shadowing the field
// names in wire protocol; they only serialise when non-zero.

type EndpointDNS struct {
	QueryType string         `yaml:"query-type,omitempty"`
	QueryName string         `yaml:"query-name,omitempty"`
	Extra     map[string]any `yaml:",inline"`
}

type EndpointSSH struct {
	Username string         `yaml:"username,omitempty"`
	Password string         `yaml:"password,omitempty"`
	Extra    map[string]any `yaml:",inline"`
}
