// SPDX-FileCopyrightText: 2024 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package api

import (
	"encoding/json"
	"fmt"
	"strings"

	"github.com/rs/zerolog/log"
	"github.com/spf13/cobra"

	"github.com/uyuni-project/uyuni-tools/shared/api"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	"github.com/uyuni-project/uyuni-tools/shared/types"
	"github.com/uyuni-project/uyuni-tools/shared/utils"
)

func parsePostData(options []string) (map[string]interface{}, error) {
	if len(options) == 0 {
		return nil, nil
	}

	var data map[string]interface{}
	if len(options) == 1 {
		if err := json.Unmarshal([]byte(options[0]), &data); err == nil {
			return data, nil
		}
		log.Debug().Msg("Failed to decode parameters as JSON, assuming key=value pairs")
	} else {
		log.Debug().Msg("Multiple options specified, assuming non JSON data")
	}

	data = map[string]interface{}{}
	for _, o := range options {
		key, value, ok := strings.Cut(o, "=")
		if !ok {
			return nil, fmt.Errorf(L("invalid parameter %q: expected key=value"), o)
		}
		data[key] = value
	}
	return data, nil
}

func runPost(_ *types.GlobalFlags, flags *apiFlags, _ *cobra.Command, args []string) error {
	log.Debug().Msgf("Running POST command %s", args[0])
	path := args[0]
	data, err := parsePostData(args[1:])
	if err != nil {
		return err
	}

	client, err := api.Init(&flags.ConnectionDetails)
	if err == nil {
		err = client.Login()
	}
	if err != nil {
		return utils.Errorf(err, L("unable to login to the server"))
	}

	res, err := api.Post[interface{}](client, path, data)
	if err != nil {
		return utils.Errorf(err, L("error in query '%s'"), path)
	}

	if !res.Success {
		log.Error().Msg(res.Message)
	}
	out, err := json.MarshalIndent(res.Result, "", "  ")
	if err != nil {
		return err
	}
	fmt.Print(string(out))

	return nil
}
