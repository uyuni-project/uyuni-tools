// SPDX-FileCopyrightText: 2027 Jay Prakash katara <katarajayprakash@icloud.com>
//
// SPDX-License-Identifier: Apache-2.0

package get

import (
	"net/http"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/api"
	"github.com/uyuni-project/uyuni-tools/shared/api/mocks"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestSystemListPassesSortingToAPI(t *testing.T) {
	client := &api.APIClient{
		BaseURL: "https://example.test/rhn/manager/api",
		Client: &mocks.MockClient{DoFunc: func(req *http.Request) (*http.Response, error) {
			testutils.AssertEquals(
				t,
				"wrong system endpoint",
				"/rhn/manager/api/system/listSystemsFiltered",
				req.URL.Path,
			)

			query := req.URL.Query()
			testutils.AssertEquals(t, "wrong sort key", "name", query.Get("sortKey"))
			testutils.AssertEquals(t, "wrong sort direction", "true", query.Get("sortDescending"))

			return testutils.GetResponse(
				http.StatusOK,
				`{"success":true,"result":{"data":[],"total":0}}`,
			)
		}},
	}

	_, _, err := (&systemFetcher{}).List(client, ListOptions{SortBy: "name", SortDescending: true})
	testutils.AssertNoError(t, "unexpected error", err)
}

func TestSystemListPassesFilterToAPI(t *testing.T) {
	tests := []struct {
		name          string
		operator      string
		value         string
		expectedValue string
	}{
		{"greater than", ">", "0", ">0"},
		{"greater than or equal", ">=", "0", ">=0"},
		{"less than", "<", "10", "<10"},
		{"less than or equal", "<=", "10", "<=10"},
		{"equal", "=", "active", "=active"},
		{"not equal", "!=", "active", "!=active"},
		{"contains", "~", "web", "web"},
		{"does not contain", "!~", "web", "!web"},
	}

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			client := &api.APIClient{
				BaseURL: "https://example.test/rhn/manager/api",
				Client: &mocks.MockClient{DoFunc: func(req *http.Request) (*http.Response, error) {
					query := req.URL.Query()

					testutils.AssertEquals(t, "wrong filter key", "extra_pkg_count", query.Get("filterKey"))
					testutils.AssertEquals(t, "wrong filter value", tt.expectedValue, query.Get("filterValue"))

					return testutils.GetResponse(
						http.StatusOK,
						`{"success":true,"result":{"data":[],"total":0}}`,
					)
				}},
			}

			_, _, err := (&systemFetcher{}).List(client, ListOptions{
				FilterKey:      "extra_pkg_count",
				FilterOperator: tt.operator,
				FilterValue:    tt.value,
			})
			testutils.AssertNoError(t, "unexpected error", err)
		})
	}
}
