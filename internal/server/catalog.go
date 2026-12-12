package server

import (
	"embed"
	"fmt"
	"io/fs"
	"strings"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

//go:embed specs/*.json
var specFiles embed.FS

// entry names one spec operation as a tool. preset fixes body fields. desc
// replaces the spec's summary and description.
type entry struct {
	op     string
	name   string
	desc   string
	preset map[string]any
	ann    *mcp.ToolAnnotations
	stream bool
}

// app is one UniFi application API and the tools made from its embedded spec.
type app struct {
	name     string
	title    string
	entries  []entry
	excluded map[string]string
}

var networkApp = app{
	name:  "network",
	title: "UniFi Network",
	entries: []entry{
		{op: "GET /v1/info", name: "unifi_get_info"},
		{op: "GET /v1/sites", name: "unifi_list_sites"},
		{op: "GET /v1/countries", name: "unifi_list_countries"},
		{op: "GET /v1/dpi/applications", name: "unifi_list_dpi_applications"},
		{op: "GET /v1/dpi/categories", name: "unifi_list_dpi_categories"},
		{op: "GET /v1/pending-devices", name: "unifi_list_pending_devices"},

		{op: "GET /v1/sites/{siteId}/devices", name: "unifi_list_devices"},
		{op: "GET /v1/sites/{siteId}/devices/{deviceId}", name: "unifi_get_device"},
		{op: "GET /v1/sites/{siteId}/devices/{deviceId}/statistics/latest", name: "unifi_get_device_statistics"},
		{op: "POST /v1/sites/{siteId}/devices", name: "unifi_adopt_device"},
		{op: "DELETE /v1/sites/{siteId}/devices/{deviceId}", name: "unifi_remove_device"},
		{op: "POST /v1/sites/{siteId}/devices/{deviceId}/actions", name: "unifi_restart_device", preset: map[string]any{"action": "RESTART"}, ann: destructive,
			desc: "Restart a UniFi device. Traffic through it stops for a minute or more."},
		{op: "POST /v1/sites/{siteId}/devices/{deviceId}/interfaces/ports/{portIdx}/actions", name: "unifi_power_cycle_port", preset: map[string]any{"action": "POWER_CYCLE"}, ann: destructive,
			desc: "Power-cycle PoE on a switch port. The attached device briefly loses power."},
		{op: "GET /v1/sites/{siteId}/device-tags", name: "unifi_list_device_tags"},

		{op: "GET /v1/sites/{siteId}/clients", name: "unifi_list_clients"},
		{op: "GET /v1/sites/{siteId}/clients/{clientId}", name: "unifi_get_client"},
		{op: "POST /v1/sites/{siteId}/clients/{clientId}/actions", name: "unifi_authorize_guest", preset: map[string]any{"action": "AUTHORIZE_GUEST_ACCESS"}, ann: idempotent,
			desc: "Authorize a hotspot guest client, optionally with time, data and rate limits."},
		{op: "POST /v1/sites/{siteId}/clients/{clientId}/actions", name: "unifi_unauthorize_guest", preset: map[string]any{"action": "UNAUTHORIZE_GUEST_ACCESS"}, ann: destructive,
			desc: "Revoke hotspot access for a guest client."},

		{op: "GET /v1/sites/{siteId}/networks", name: "unifi_list_networks"},
		{op: "GET /v1/sites/{siteId}/networks/{networkId}", name: "unifi_get_network"},
		{op: "GET /v1/sites/{siteId}/networks/{networkId}/references", name: "unifi_get_network_references"},
		{op: "POST /v1/sites/{siteId}/networks", name: "unifi_create_network"},
		{op: "PUT /v1/sites/{siteId}/networks/{networkId}", name: "unifi_update_network"},
		{op: "DELETE /v1/sites/{siteId}/networks/{networkId}", name: "unifi_delete_network"},

		{op: "GET /v1/sites/{siteId}/wifi/broadcasts", name: "unifi_list_wifi_broadcasts"},
		{op: "GET /v1/sites/{siteId}/wifi/broadcasts/{wifiBroadcastId}", name: "unifi_get_wifi_broadcast"},
		{op: "POST /v1/sites/{siteId}/wifi/broadcasts", name: "unifi_create_wifi_broadcast"},
		{op: "PUT /v1/sites/{siteId}/wifi/broadcasts/{wifiBroadcastId}", name: "unifi_update_wifi_broadcast"},
		{op: "DELETE /v1/sites/{siteId}/wifi/broadcasts/{wifiBroadcastId}", name: "unifi_delete_wifi_broadcast"},

		{op: "GET /v1/sites/{siteId}/firewall/zones", name: "unifi_list_firewall_zones"},
		{op: "GET /v1/sites/{siteId}/firewall/zones/{firewallZoneId}", name: "unifi_get_firewall_zone"},
		{op: "POST /v1/sites/{siteId}/firewall/zones", name: "unifi_create_firewall_zone"},
		{op: "PUT /v1/sites/{siteId}/firewall/zones/{firewallZoneId}", name: "unifi_update_firewall_zone"},
		{op: "DELETE /v1/sites/{siteId}/firewall/zones/{firewallZoneId}", name: "unifi_delete_firewall_zone"},

		{op: "GET /v1/sites/{siteId}/firewall/policies", name: "unifi_list_firewall_policies"},
		{op: "GET /v1/sites/{siteId}/firewall/policies/{firewallPolicyId}", name: "unifi_get_firewall_policy"},
		{op: "GET /v1/sites/{siteId}/firewall/policies/ordering", name: "unifi_get_firewall_policy_ordering"},
		{op: "POST /v1/sites/{siteId}/firewall/policies", name: "unifi_create_firewall_policy"},
		{op: "PUT /v1/sites/{siteId}/firewall/policies/{firewallPolicyId}", name: "unifi_update_firewall_policy"},
		{op: "PATCH /v1/sites/{siteId}/firewall/policies/{firewallPolicyId}", name: "unifi_patch_firewall_policy"},
		{op: "PUT /v1/sites/{siteId}/firewall/policies/ordering", name: "unifi_update_firewall_policy_ordering"},
		{op: "DELETE /v1/sites/{siteId}/firewall/policies/{firewallPolicyId}", name: "unifi_delete_firewall_policy"},

		{op: "GET /v1/sites/{siteId}/acl-rules", name: "unifi_list_acl_rules"},
		{op: "GET /v1/sites/{siteId}/acl-rules/{aclRuleId}", name: "unifi_get_acl_rule"},
		{op: "GET /v1/sites/{siteId}/acl-rules/ordering", name: "unifi_get_acl_rule_ordering"},
		{op: "POST /v1/sites/{siteId}/acl-rules", name: "unifi_create_acl_rule"},
		{op: "PUT /v1/sites/{siteId}/acl-rules/{aclRuleId}", name: "unifi_update_acl_rule"},
		{op: "PUT /v1/sites/{siteId}/acl-rules/ordering", name: "unifi_update_acl_rule_ordering"},
		{op: "DELETE /v1/sites/{siteId}/acl-rules/{aclRuleId}", name: "unifi_delete_acl_rule"},

		{op: "GET /v1/sites/{siteId}/dns/policies", name: "unifi_list_dns_policies"},
		{op: "GET /v1/sites/{siteId}/dns/policies/{dnsPolicyId}", name: "unifi_get_dns_policy"},
		{op: "POST /v1/sites/{siteId}/dns/policies", name: "unifi_create_dns_policy"},
		{op: "PUT /v1/sites/{siteId}/dns/policies/{dnsPolicyId}", name: "unifi_update_dns_policy"},
		{op: "DELETE /v1/sites/{siteId}/dns/policies/{dnsPolicyId}", name: "unifi_delete_dns_policy"},

		{op: "GET /v1/sites/{siteId}/traffic-matching-lists", name: "unifi_list_traffic_matching_lists"},
		{op: "GET /v1/sites/{siteId}/traffic-matching-lists/{trafficMatchingListId}", name: "unifi_get_traffic_matching_list"},
		{op: "POST /v1/sites/{siteId}/traffic-matching-lists", name: "unifi_create_traffic_matching_list"},
		{op: "PUT /v1/sites/{siteId}/traffic-matching-lists/{trafficMatchingListId}", name: "unifi_update_traffic_matching_list"},
		{op: "DELETE /v1/sites/{siteId}/traffic-matching-lists/{trafficMatchingListId}", name: "unifi_delete_traffic_matching_list"},

		{op: "GET /v1/sites/{siteId}/hotspot/vouchers", name: "unifi_list_vouchers"},
		{op: "GET /v1/sites/{siteId}/hotspot/vouchers/{voucherId}", name: "unifi_get_voucher"},
		{op: "POST /v1/sites/{siteId}/hotspot/vouchers", name: "unifi_create_vouchers"},
		{op: "DELETE /v1/sites/{siteId}/hotspot/vouchers/{voucherId}", name: "unifi_delete_voucher"},
		{op: "DELETE /v1/sites/{siteId}/hotspot/vouchers", name: "unifi_delete_vouchers"},

		{op: "GET /v1/sites/{siteId}/hotspot/guests", name: "unifi_list_hotspot_guests"},
		{op: "GET /v1/sites/{siteId}/hotspot/guests/{guestId}", name: "unifi_get_hotspot_guest"},
		{op: "DELETE /v1/sites/{siteId}/hotspot/guests/{guestId}", name: "unifi_end_guest_access"},
		{op: "DELETE /v1/sites/{siteId}/hotspot/guests", name: "unifi_end_guest_access_by_filter"},
		{op: "POST /v1/sites/{siteId}/hotspot/guests/{guestId}/personal-wifi-password", name: "unifi_issue_personal_wifi_password"},
		{op: "DELETE /v1/sites/{siteId}/hotspot/guests/{guestId}/personal-wifi-password", name: "unifi_revoke_personal_wifi_password"},

		{op: "GET /v1/sites/{siteId}/wans", name: "unifi_list_wans"},
		{op: "GET /v1/sites/{siteId}/vpn/servers", name: "unifi_list_vpn_servers"},
		{op: "GET /v1/sites/{siteId}/vpn/site-to-site-tunnels", name: "unifi_list_site_to_site_tunnels"},
		{op: "GET /v1/sites/{siteId}/radius/profiles", name: "unifi_list_radius_profiles"},

		{op: "GET /v1/sites/{siteId}/switching/lags", name: "unifi_list_lags"},
		{op: "GET /v1/sites/{siteId}/switching/lags/{lagId}", name: "unifi_get_lag"},
		{op: "GET /v1/sites/{siteId}/switching/mc-lag-domains", name: "unifi_list_mc_lag_domains"},
		{op: "GET /v1/sites/{siteId}/switching/mc-lag-domains/{mcLagDomainId}", name: "unifi_get_mc_lag_domain"},
		{op: "GET /v1/sites/{siteId}/switching/switch-stacks", name: "unifi_list_switch_stacks"},
		{op: "GET /v1/sites/{siteId}/switching/switch-stacks/{switchStackId}", name: "unifi_get_switch_stack"},
	},
}

var protectApp = app{
	name:  "protect",
	title: "UniFi Protect",
	entries: []entry{
		{op: "GET /v1/meta/info", name: "unifi_protect_get_info"},
		{op: "GET /v1/nvrs", name: "unifi_protect_get_nvr"},

		{op: "GET /v1/subscribe/events", name: "unifi_protect_watch_events", stream: true},
		{op: "GET /v1/subscribe/devices", name: "unifi_protect_watch_devices", stream: true},
		{op: "GET /v1/subscribe/updates", name: "unifi_protect_watch_updates", stream: true},

		{op: "GET /v1/cameras", name: "unifi_protect_list_cameras"},
		{op: "GET /v1/cameras/{id}", name: "unifi_protect_get_camera"},
		{op: "GET /v1/cameras/{id}/snapshot", name: "unifi_protect_get_camera_snapshot"},
		{op: "PATCH /v1/cameras/{id}", name: "unifi_protect_update_camera"},
		{op: "GET /v1/cameras/{id}/rtsps-stream", name: "unifi_protect_get_rtsps_streams"},
		{op: "POST /v1/cameras/{id}/rtsps-stream", name: "unifi_protect_create_rtsps_streams"},
		{op: "DELETE /v1/cameras/{id}/rtsps-stream", name: "unifi_protect_delete_rtsps_streams"},
		{op: "POST /v1/cameras/{id}/ptz/goto/{slot}", name: "unifi_protect_goto_ptz_preset", ann: destructive},
		{op: "POST /v1/cameras/{id}/ptz/patrol/start/{slot}", name: "unifi_protect_start_ptz_patrol", ann: destructive},
		{op: "POST /v1/cameras/{id}/ptz/patrol/stop", name: "unifi_protect_stop_ptz_patrol", ann: destructive},
		{op: "POST /v1/pos/cameras/{id}/transactions", name: "unifi_protect_create_pos_transaction"},

		{op: "GET /v1/lights", name: "unifi_protect_list_lights"},
		{op: "GET /v1/lights/{id}", name: "unifi_protect_get_light"},
		{op: "PATCH /v1/lights/{id}", name: "unifi_protect_update_light"},

		{op: "GET /v1/sensors", name: "unifi_protect_list_sensors"},
		{op: "GET /v1/sensors/{id}", name: "unifi_protect_get_sensor"},
		{op: "PATCH /v1/sensors/{id}", name: "unifi_protect_update_sensor"},

		{op: "GET /v1/chimes", name: "unifi_protect_list_chimes"},
		{op: "GET /v1/chimes/{id}", name: "unifi_protect_get_chime"},
		{op: "PATCH /v1/chimes/{id}", name: "unifi_protect_update_chime"},

		{op: "GET /v1/viewers", name: "unifi_protect_list_viewers"},
		{op: "GET /v1/viewers/{id}", name: "unifi_protect_get_viewer"},
		{op: "PATCH /v1/viewers/{id}", name: "unifi_protect_update_viewer"},

		{op: "GET /v1/liveviews", name: "unifi_protect_list_liveviews"},
		{op: "GET /v1/liveviews/{id}", name: "unifi_protect_get_liveview"},
		{op: "POST /v1/liveviews", name: "unifi_protect_create_liveview"},
		{op: "PATCH /v1/liveviews/{id}", name: "unifi_protect_update_liveview"},

		{op: "GET /v1/bridges", name: "unifi_protect_list_bridges"},
		{op: "GET /v1/bridges/{id}", name: "unifi_protect_get_bridge"},
		{op: "PATCH /v1/bridges/{id}", name: "unifi_protect_update_bridge"},

		{op: "GET /v1/link-stations", name: "unifi_protect_list_link_stations"},
		{op: "GET /v1/link-stations/{id}", name: "unifi_protect_get_link_station"},
		{op: "PATCH /v1/link-stations/{id}", name: "unifi_protect_update_link_station"},

		{op: "GET /v1/speakers", name: "unifi_protect_list_speakers"},
		{op: "GET /v1/speakers/{id}", name: "unifi_protect_get_speaker"},
		{op: "PATCH /v1/speakers/{id}", name: "unifi_protect_update_speaker"},
		{op: "POST /v1/speakers/{id}/test-sound", name: "unifi_protect_test_speaker_sound", ann: destructive},
		{op: "POST /v1/speakers/{id}/stop-siren", name: "unifi_protect_stop_speaker_siren", ann: destructive},

		{op: "GET /v1/sirens", name: "unifi_protect_list_sirens"},
		{op: "GET /v1/sirens/{id}", name: "unifi_protect_get_siren"},
		{op: "PATCH /v1/sirens/{id}", name: "unifi_protect_update_siren"},
		{op: "POST /v1/sirens/{id}/play", name: "unifi_protect_play_siren", ann: destructive},
		{op: "POST /v1/sirens/{id}/stop", name: "unifi_protect_stop_siren", ann: destructive},
		{op: "POST /v1/sirens/{id}/test-sound", name: "unifi_protect_test_siren_sound", ann: destructive},

		{op: "GET /v1/relays", name: "unifi_protect_list_relays"},
		{op: "GET /v1/relays/{id}", name: "unifi_protect_get_relay"},
		{op: "PATCH /v1/relays/{id}", name: "unifi_protect_update_relay"},
		{op: "POST /v1/relays/{id}/outputs/{outputId}/activate", name: "unifi_protect_activate_relay_output", ann: destructive},

		{op: "GET /v1/alarm-hubs", name: "unifi_protect_list_alarm_hubs"},
		{op: "GET /v1/alarm-hubs/{id}", name: "unifi_protect_get_alarm_hub"},
		{op: "PATCH /v1/alarm-hubs/{id}", name: "unifi_protect_update_alarm_hub"},
		{op: "POST /v1/alarm-hubs/{id}/outputs/{outputId}/trigger", name: "unifi_protect_trigger_alarm_hub_output", ann: destructive},
		{op: "POST /v1/alarm-manager/webhook/{id}", name: "unifi_protect_send_alarm_webhook", ann: destructive},

		{op: "GET /v1/fobs", name: "unifi_protect_list_fobs"},
		{op: "GET /v1/fobs/{id}", name: "unifi_protect_get_fob"},
		{op: "PATCH /v1/fobs/{id}", name: "unifi_protect_update_fob"},

		{op: "GET /v1/arm-profiles", name: "unifi_protect_list_arm_profiles"},
		{op: "POST /v1/arm-profiles", name: "unifi_protect_create_arm_profile"},
		{op: "PATCH /v1/arm-profiles/{id}", name: "unifi_protect_update_arm_profile"},
		{op: "DELETE /v1/arm-profiles/{id}", name: "unifi_protect_delete_arm_profile"},
		{op: "PATCH /v1/arm-profiles/settings", name: "unifi_protect_set_arm_profile"},
		{op: "POST /v1/arm-profiles/enable", name: "unifi_protect_enable_arm_alarm", ann: destructive},
		{op: "POST /v1/arm-profiles/disable", name: "unifi_protect_disable_arm_alarm", ann: destructive},

		{op: "GET /v1/external/arm-profiles", name: "unifi_protect_list_external_arm_profiles"},
		{op: "GET /v1/external/arm-profiles/{id}", name: "unifi_protect_get_external_arm_profile"},
		{op: "POST /v1/external/arm-profiles", name: "unifi_protect_create_external_arm_profile"},
		{op: "PATCH /v1/external/arm-profiles/{id}", name: "unifi_protect_update_external_arm_profile"},
		{op: "DELETE /v1/external/arm-profiles/{id}", name: "unifi_protect_delete_external_arm_profile"},
		{op: "POST /v1/external/arm-profiles/{id}/actions/arm", name: "unifi_protect_arm_external_profile", ann: destructive},
		{op: "POST /v1/external/arm-profiles/{id}/actions/disarm", name: "unifi_protect_disarm_external_profile", ann: destructive},

		{op: "GET /v1/users", name: "unifi_protect_list_users"},
		{op: "GET /v1/users/{id}", name: "unifi_protect_get_user"},
		{op: "GET /v1/ulp-users", name: "unifi_protect_list_identity_users"},
		{op: "GET /v1/ulp-users/{id}", name: "unifi_protect_get_identity_user"},

		{op: "GET /v1/files/{fileType}", name: "unifi_protect_list_files"},
	},
	excluded: map[string]string{
		"POST /v1/cameras/{id}/talkback-session":        "the session streams live audio, which a tool call cannot carry",
		"POST /v1/files/{fileType}":                     "the upload is a multipart binary file",
		"POST /v1/cameras/{id}/disable-mic-permanently": "the change cannot be undone",
	},
}

// load parses the app's embedded spec at specs/<name>-<version>.json.
func (a app) load() (*spec, error) {
	files, err := fs.Glob(specFiles, "specs/"+a.name+"-*.json")
	if err != nil {
		return nil, err
	}
	if len(files) != 1 {
		return nil, fmt.Errorf("want one %s spec in specs/, found %d", a.name, len(files))
	}
	data, err := specFiles.ReadFile(files[0])
	if err != nil {
		return nil, err
	}
	version := strings.TrimSuffix(strings.TrimPrefix(files[0], "specs/"+a.name+"-"), ".json")
	s, err := loadSpec(version, data)
	if err != nil {
		return nil, fmt.Errorf("%s spec: %w", a.name, err)
	}
	return s, nil
}
