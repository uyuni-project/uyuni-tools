// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"bytes"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

// TestGetContainerImage tests GetContainerImage method
// Covering different scenarios: defaults, empty values, and overriding values.
func TestGetContainerImage(t *testing.T) {
	tests := []struct {
		name           string
		proxyFlags     ProxyImageFlags
		expectedResult string
		description    string
	}{
		// Defaults and overriding values
		{
			name: "no image details",
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{
					Host: "default/image",
				},
				Tag: "tag",
				Httpd: types.ImageFlags{
					Name: "",
					Tag:  "",
				},
			},
			expectedResult: "default/image:tag",
		},
		{
			name: "httpd image with registry",
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{
					Host: "default",
				},
				Tag: "tag",
				Httpd: types.ImageFlags{
					Name: "image/proxy-httpd",
					Tag:  "mytag",
				},
			},
			expectedResult: "default/image/proxy-httpd:mytag",
		},
		{
			name: "httpd image name is appended to registry when it does not include registry",
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{
					Host: "default/extra/image",
				},
				Tag: "tag",
				Httpd: types.ImageFlags{
					Name: "default/image/proxy-httpd",
					Tag:  "mytag",
				},
			},
			expectedResult: "default/extra/image/default/image/proxy-httpd:mytag",
		},

		// domain usage
		{
			name: "custom full httpd registry image name",
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{
					Host: "registry.suse.com/suse/some/paths/",
				},
				Tag: "1.0.0",
				Httpd: types.ImageFlags{
					Name: "uyuni/proxy-httpd",
					Tag:  "2.0.0",
				},
			},
			expectedResult: "registry.suse.com/suse/some/paths/uyuni/proxy-httpd:2.0.0",
		},
		{
			name: "fqdn httpd image overrides registry",
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{
					Host: "some.other.domain/suse/manager/5.0/x86_64",
				},
				Tag: "1.0.0",
				Httpd: types.ImageFlags{
					Name: "httpd.specific.domain/suse/manager/5.0/x86_64/proxy-httpd",
					Tag:  "",
				},
			},
			expectedResult: "httpd.specific.domain/suse/manager/5.0/x86_64/proxy-httpd:1.0.0",
		},
		{
			name: "httpd with name-only image appended to registry",
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{
					Host: "registry.suse.com/suse/manager/5.0/x86_64",
				},
				Tag: "1.0.0",
				Httpd: types.ImageFlags{
					Name: "other-proxy-httpd",
					Tag:  "",
				},
			},
			expectedResult: "registry.suse.com/suse/manager/5.0/x86_64/other-proxy-httpd:1.0.0",
		},
		{
			name: "httpd with embedded tag ignores global and container tag",
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{
					Host: "registry.suse.com/suse/manager/5.0/x86_64",
				},
				Tag: "1.0.0",
				Httpd: types.ImageFlags{
					Name: "httpd.specific.domain/proxy-httpd:custom",
					Tag:  "2.0.0",
				},
			},
			expectedResult: "httpd.specific.domain/proxy-httpd:custom",
		},
		{
			name: "httpd with path-only image name",
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{
					Host: "registry.suse.com/uyuni",
				},
				Tag: "1.0.0",
				Httpd: types.ImageFlags{
					Name: "path/to/proxy-httpd",
					Tag:  "",
				},
			},
			expectedResult: "registry.suse.com/uyuni/path/to/proxy-httpd:1.0.0",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			actual := tt.proxyFlags.GetContainerImage("httpd")
			testutils.AssertEquals(t, "GetContainerImage('httpd')", tt.expectedResult, actual)
		})
	}
}

func TestValidateImageFlags(t *testing.T) {
	tests := []struct {
		name           string
		args           []string
		proxyFlags     ProxyImageFlags
		expectedWarn   string
		unexpectedWarn string
	}{
		{
			name: "both registry and registry-host set",
			args: []string{"--registry", "old.example.com", "--registry-host", "new.example.com"},
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{Host: "old.example.com"},
			},
			expectedWarn: "Both --registry and --registry-host are set",
		},
		{
			name: "registry-host ignored when httpd-image has fqdn",
			args: []string{"--registry-host", "other.example.com", "--httpd-image", "httpd.example.com/proxy-httpd"},
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{Host: "other.example.com"},
				Httpd:    types.ImageFlags{Name: "httpd.example.com/proxy-httpd"},
			},
			expectedWarn: "--registry-host is ignored because --httpd-image",
		},
		{
			name: "scc credentials ignored for non-scc registry",
			args: []string{"--registry-host", "other.example.com", "--scc-user", "u1"},
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{Host: "other.example.com"},
				SCC:      types.SCCCredentials{User: "u1"},
			},
			expectedWarn: "SCC credentials (--scc-user/--scc-password) are ignored",
		},
		{
			name: "registry credentials ignored for registry.suse.com",
			args: []string{"--registry-host", "registry.suse.com", "--registry-user", "u1"},
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{Host: "registry.suse.com", User: "u1"},
			},
			expectedWarn: "Registry credentials (--registry-user/--registry-password) are ignored",
		},
		{
			name: "no warning for valid registry-host and relative image",
			args: []string{"--registry-host", "other.example.com", "--httpd-image", "custom/proxy-httpd"},
			proxyFlags: ProxyImageFlags{
				Registry: types.Registry{Host: "other.example.com"},
				Httpd:    types.ImageFlags{Name: "custom/proxy-httpd"},
			},
			unexpectedWarn: "ignored",
		},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var buf bytes.Buffer
			origLogger := log.Logger
			log.Logger = zerolog.New(&buf)
			defer func() { log.Logger = origLogger }()

			cmd := &cobra.Command{Use: "test"}
			AddSCCFlag(cmd)
			AddImageFlags(cmd)
			testutils.AssertNoError(t, "ParseFlags failed", cmd.ParseFlags(tt.args))

			tt.proxyFlags.ValidateImageFlags(cmd)

			output := buf.String()
			if tt.expectedWarn != "" && !strings.Contains(output, tt.expectedWarn) {
				t.Errorf("expected warning containing %q, got %q", tt.expectedWarn, output)
			}
			if tt.unexpectedWarn != "" && strings.Contains(output, tt.unexpectedWarn) {
				t.Errorf("unexpected warning containing %q, got %q", tt.unexpectedWarn, output)
			}
		})
	}
}
