// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package kubernetes

import (
	"os"
	"path"
	"strings"
	"testing"

	"github.com/rs/zerolog"
	"github.com/uyuni-project/uyuni-tools/shared/testutils"
)

func TestFetchConfigMapCreateError(t *testing.T) {
	missingDir := path.Join(t.TempDir(), "nonexistent")
	expectedPath := path.Join(missingDir, "configmap")

	got, err := fetchConfigMap(missingDir, "default")
	if err == nil {
		t.Fatalf("expected error when creating configmap in missing directory, got nil")
	}
	testutils.AssertEquals(t, "Expected empty path on error", "", got)
	if !strings.Contains(err.Error(), expectedPath) {
		t.Errorf("expected error %q to contain %q", err.Error(), expectedPath)
	}
}

func TestFetchPodYamlCreateError(t *testing.T) {
	origGetPods := getPods
	defer func() { getPods = origGetPods }()

	getPods = func(_ string, _ string) ([]string, error) {
		return []string{"pod-a", "pod-b"}, nil
	}

	missingDir := path.Join(t.TempDir(), "nonexistent")
	files, err := fetchPodYaml(missingDir, "default", "app=uyuni")
	testutils.AssertNoError(t, "fetchPodYaml should not return an error when pod file creation fails", err)
	testutils.AssertEquals(t, "Expected no files created", 0, len(files))
}

func TestFetchPodYamlSuccess(t *testing.T) {
	origGetPods := getPods
	origRunCmdOutput := runCmdOutput
	defer func() {
		getPods = origGetPods
		runCmdOutput = origRunCmdOutput
	}()

	getPods = func(_ string, _ string) ([]string, error) {
		return []string{"pod-a", "pod-b"}, nil
	}
	runCmdOutput = func(_ zerolog.Level, _ string, _ ...string) ([]byte, error) {
		return []byte("kind: Pod\n"), nil
	}

	dir := t.TempDir()
	files, err := fetchPodYaml(dir, "default", "app=uyuni")
	testutils.AssertNoError(t, "fetchPodYaml should succeed", err)
	expected := []string{
		path.Join(dir, "pod-pod-a"),
		path.Join(dir, "pod-pod-b"),
	}
	testutils.AssertEquals(t, "Unexpected pod files", expected, files)

	for _, f := range files {
		content, readErr := os.ReadFile(f)
		testutils.AssertNoError(t, "failed to read created pod file", readErr)
		testutils.AssertEquals(t, "Unexpected pod file content", "kind: Pod\n", string(content))
	}
}
