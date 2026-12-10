// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package kubernetes

import (
	"fmt"
	"os"
	"path"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
	"github.com/uyuni-project/uyuni-tools/shared/utils"
)

// RunSupportConfigOnKubernetesHost will run supportconfig command on kubernetes machine.
func RunSupportConfigOnKubernetesHost(dir string, namespace string, filter string) ([]string, error) {
	files, err := utils.RunSupportConfigOnHost()
	if err != nil {
		return files, err
	}

	configmapFilename, err := fetchConfigMap(dir, namespace)
	if err != nil {
		log.Warn().Msg(L("cannot retrieve any configmap"))
	} else {
		files = append(files, configmapFilename)
	}

	podFilename, err := fetchPodYaml(dir, namespace, filter)
	if err != nil {
		log.Warn().Msg(L("cannot retrieve any pod"))
	} else {
		files = append(files, podFilename...)
	}

	return files, nil
}

var (
	runCmdOutput = utils.RunCmdOutput
	getPods      = GetPods
)

func fetchConfigMap(dir string, namespace string) (string, error) {
	configmapPath := path.Join(dir, "configmap")
	configmapFile, err := os.Create(configmapPath)
	if err != nil {
		return "", utils.Errorf(err, L("cannot create %s"), configmapPath)
	}
	defer configmapFile.Close()
	out, err := runCmdOutput(zerolog.DebugLevel, "kubectl", "get", "configmap", "-o", "yaml", "-n", namespace)
	if err != nil {
		return "", utils.Errorf(err, L("cannot fetch configmap"))
	}

	_, err = configmapFile.WriteString(string(out))
	if err != nil {
		return "", err
	}
	return configmapPath, nil
}

func fetchPodYaml(dir string, namespace string, filter string) ([]string, error) {
	pods, err := getPods(namespace, filter)
	if err != nil {
		return []string{}, utils.Errorf(err, L("cannot check for pods in %s"), filter)
	}

	var podsFile []string
	for _, pod := range pods {
		if podPath, ok := fetchSinglePodYaml(dir, namespace, pod); ok {
			podsFile = append(podsFile, podPath)
		}
	}
	return podsFile, nil
}

func fetchSinglePodYaml(dir string, namespace string, pod string) (string, bool) {
	podPath := path.Join(dir, fmt.Sprintf("pod-%s", pod))
	podFile, err := os.Create(podPath)
	if err != nil {
		log.Warn().Msgf(L("failed to create %s"), podPath)
		return "", false
	}
	defer podFile.Close()

	out, err := runCmdOutput(zerolog.DebugLevel, "kubectl", "get", "pod", pod, "-o", "yaml", "-n", namespace)
	if err != nil {
		log.Warn().Msgf(L("failed to fetch info for pod %s"), podPath)
		return "", false
	}

	_, err = podFile.WriteString(string(out))
	if err != nil {
		log.Warn().Msgf(L("failed to write in %s"), podPath)
		return "", false
	}
	return podPath, true
}
