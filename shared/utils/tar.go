// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"archive/tar"
	"compress/gzip"
	"errors"
	"io"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/rs/zerolog/log"
	. "github.com/uyuni-project/uyuni-tools/shared/l10n"
)

// ExtractTarGz extracts a tar.gz file to dstPath.
func ExtractTarGz(tarballPath string, dstPath string) error {
	absDstPath, err := filepath.Abs(dstPath)
	if err != nil {
		return err
	}

	reader, err := os.Open(tarballPath)
	if err != nil {
		return err
	}
	defer reader.Close()

	archive, err := gzip.NewReader(reader)
	if err != nil {
		return err
	}
	defer archive.Close()

	tarReader := tar.NewReader(archive)
	for {
		header, err := tarReader.Next()
		if errors.Is(err, io.EOF) {
			break
		} else if err != nil {
			return err
		}

		targetPath, err := filepath.Abs(filepath.Join(absDstPath, header.Name))
		if err != nil {
			return err
		}
		if !isWithinDir(absDstPath, targetPath) {
			log.Warn().Msgf(
				L("Skipping extraction of %[1]s in %[2]s file as it resolves outside the target path"),
				header.Name, tarballPath,
			)
			continue
		}

		info := header.FileInfo()
		switch header.Typeflag {
		case tar.TypeDir:
			log.Debug().Msgf("Creating folder %s", targetPath)
			if err = os.MkdirAll(targetPath, info.Mode()); err != nil {
				return err
			}
		case tar.TypeSymlink:
			log.Debug().Msgf("Creating symlink %s -> %s", targetPath, header.Linkname)
			err = extractTarSymlink(absDstPath, targetPath, header.Linkname, tarballPath, header.Name)
			if err != nil {
				return err
			}
		case tar.TypeReg:
			log.Debug().Msgf("Extracting file %s", targetPath)
			if err = extractTarFile(targetPath, info.Mode(), tarReader); err != nil {
				return err
			}
		default:
			log.Debug().Msgf("Skipping unsupported tar entry %s of type %d", header.Name, header.Typeflag)
		}
	}

	return nil
}

func isWithinDir(baseDir string, targetPath string) bool {
	rel, err := filepath.Rel(baseDir, targetPath)
	if err != nil {
		return false
	}
	return rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func extractTarFile(targetPath string, mode os.FileMode, r io.Reader) error {
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return err
	}
	file, err := os.OpenFile(targetPath, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, mode)
	if err != nil {
		return err
	}
	if _, err := io.Copy(file, r); err != nil {
		_ = file.Close()
		return err
	}
	return file.Close()
}

func extractTarSymlink(absDstPath, targetPath, linkname, tarballPath, entryName string) error {
	if filepath.IsAbs(linkname) {
		log.Warn().Msgf(
			L("Skipping extraction of %[1]s in %[2]s file as it resolves outside the target path"),
			entryName, tarballPath,
		)
		return nil
	}
	resolvedTarget, err := filepath.Abs(filepath.Join(filepath.Dir(targetPath), linkname))
	if err != nil {
		return err
	}
	if !isWithinDir(absDstPath, resolvedTarget) {
		log.Warn().Msgf(
			L("Skipping extraction of %[1]s in %[2]s file as it resolves outside the target path"),
			entryName, tarballPath,
		)
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(targetPath), 0755); err != nil {
		return err
	}
	if err := os.Remove(targetPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return os.Symlink(linkname, targetPath)
}

// TarGz holds a .tar.gz to write it to a file.
type TarGz struct {
	fileWriter *os.File
	tarWriter  *tar.Writer
	gzipWriter *gzip.Writer
}

// NewTarGz create a targz object with writers opened.
// A successful call should be followed with a close.
func NewTarGz(path string) (*TarGz, error) {
	var targz TarGz
	var err error
	targz.fileWriter, err = os.Create(path)
	if err != nil {
		return nil, Errorf(err, L("failed to write tar.gz to %s"), path)
	}

	targz.gzipWriter = gzip.NewWriter(targz.fileWriter)
	targz.tarWriter = tar.NewWriter(targz.gzipWriter)
	return &targz, nil
}

// Close stops all the writers.
func (t *TarGz) Close() {
	t.tarWriter.Close()
	t.gzipWriter.Close()
	t.fileWriter.Close()
}

// AddFile adds the file or directory entry at filepath to the archive as entrypath.
func (t *TarGz) AddFile(sourcePath string, entrypath string) error {
	info, err := os.Lstat(sourcePath)
	if err != nil {
		return err
	}

	link := ""
	if info.Mode()&os.ModeSymlink != 0 {
		link, err = os.Readlink(sourcePath)
		if err != nil {
			return err
		}
	}

	header, err := tar.FileInfoHeader(info, link)
	if err != nil {
		return err
	}

	header.Name = entrypath
	if err = t.tarWriter.WriteHeader(header); err != nil {
		return err
	}

	if info.Mode()&os.ModeSymlink != 0 {
		return nil
	}

	if info.IsDir() {
		entries, err := os.ReadDir(sourcePath)
		if err != nil {
			return err
		}

		for _, entry := range entries {
			childSourcePath := filepath.Join(sourcePath, entry.Name())
			childEntryPath := path.Join(entrypath, entry.Name())
			if err := t.AddFile(childSourcePath, childEntryPath); err != nil {
				return err
			}
		}

		return nil
	}

	file, err := os.Open(sourcePath)
	if err != nil {
		return err
	}
	defer file.Close()

	if _, err = io.Copy(t.tarWriter, file); err != nil {
		return err
	}
	return nil
}
