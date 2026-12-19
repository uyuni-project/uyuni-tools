// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package utils

import (
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

// InstallSSLFlags holds all the flags values related to SSL for installation.
type InstallSSLFlags struct {
	types.SSLCertGenerationFlags `mapstructure:",squash"`
	// Ca is the certification authority chain used for the server certificate.
	Ca types.CaChain
	// Server is the SSL certificate and key pair for the apache server.
	Server types.SSLPair
	// DB is the SSL key pair and the corresponding CA chain for local database.
	// If the CA chain is not provided, the main one will be assumed.
	DB SSLFlags
}

// SSLFlags represents an SSL certificate and key with the CA chain.
type SSLFlags struct {
	types.SSLPair `mapstructure:",squash"`
	CA            types.CaChain
}

// KubernetesFlags stores Uyuni and Cert Manager kubernetes specific parameters.
type KubernetesFlags struct {
	Uyuni       types.ChartFlags
	CertManager types.ChartFlags
}

// HubXmlrpcFlags contains settings for Hub XMLRPC container.
type HubXmlrpcFlags struct {
	Replicas  int
	Image     types.ImageFlags `mapstructure:",squash"`
	IsChanged bool
}

// CocoFlags contains settings for coco attestation container.
type CocoFlags struct {
	Replicas  int
	Image     types.ImageFlags `mapstructure:",squash"`
	IsChanged bool
}

// SalineFlags contains settings for Saline container.
type SalineFlags struct {
	Port      int
	Replicas  int
	Image     types.ImageFlags `mapstructure:",squash"`
	IsChanged bool
}

// TFTPDFlags contains settings for the TFTP container.
type TFTPDFlags struct {
	Enable    bool
	Image     types.ImageFlags `mapstructure:",squash"`
	IsChanged bool
}

// NodeExporterFlags contains settings for the Prometheus node exporter of the server container.
type NodeExporterFlags struct {
	// Port is the host port the node exporter is published on.
	Port int
}

// VolumeFlags stores the persistent volume claims configuration.
type VolumesFlags struct {
	// Class is the default storage class for all the persistent volume claims.
	Class string
	// Database is the configuration of the var-pgsql volume.
	Database VolumeFlags
	// Packages is the configuration of the var-spacewalk volume containing the synchronizede repositories.
	Packages VolumeFlags
	// Www is the configuration of the srv-www volume containing the imags and distributions.
	Www VolumeFlags
	// Cache is the configuration of the var-cache volume.
	Cache VolumeFlags
	// Mirror is the PersistentVolume name to use in case of a mirror setup.
	// An empty value means no mirror will be used.
	Mirror string
}

// VolumeFlags is the configuration of one volume.
type VolumeFlags struct {
	// Size is the requested size of the volume using kubernetes values like '100Gi'.
	Size string
	// Class is the storage class of the volume.
	Class string
}
