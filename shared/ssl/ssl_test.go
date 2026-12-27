// SPDX-FileCopyrightText: 2026 SUSE LLC
//
// SPDX-License-Identifier: Apache-2.0

package ssl

import (
	"os"
	"path"
	"strings"
	"testing"

	"github.com/uyuni-project/uyuni-tools/shared/testutils"
	"github.com/uyuni-project/uyuni-tools/shared/types"
)

func TestReadCertificatesRootCa(t *testing.T) {
	actual, err := readCertificates("testdata/chain1/root-ca.crt")
	testutils.AssertNoError(t, "error not nil", err)
	testutils.AssertEquals(t, "Didn't get the expected certificates count", 1, len(actual))
	testutils.AssertTrue(t, "CA should be root", actual[0].isRoot)
}

func TestReadCertificatesNoCa(t *testing.T) {
	actual, err := readCertificates("testdata/chain1/server.crt")
	testutils.AssertNoError(t, "error not nil", err)
	testutils.AssertEquals(t, "Didn't get the expected certificates count", 1, len(actual))
	testutils.AssertTrue(t, "Shouldn't be a CA certificate", !actual[0].isCa)
}

func TestReadCertificatesMultiple(t *testing.T) {
	actual, err := readCertificates("testdata/chain1/intermediate-ca.crt")
	testutils.AssertNoError(t, "error not nil", err)
	testutils.AssertEquals(t, "Didn't get the expected certificates count", 2, len(actual))

	content := string(actual[0].content)
	testutils.AssertTrue(t, "Wrong certificate content:\n"+content,
		strings.HasPrefix(content, "-----BEGIN CERTIFICATE-----\nMIIEXjCCA0agA") &&
			strings.HasSuffix(content, "nrUN5m7Y0taw4qrOVOZRmGXu\n-----END CERTIFICATE-----\n"))

	testutils.AssertEquals(t, "Wrong certificate subject",
		"C=DE, ST=STATE, O=ORG, OU=ORGUNIT, CN=TeamCA",
		canonicalizeOpenSSLOutput(actual[1].subject),
	)

	testutils.AssertEquals(t, "Wrong subject hash", "85a51924", actual[1].subjectHash)

	testutils.AssertEquals(t, "Wrong certificate issuer",
		"C=DE, ST=STATE, L=CITY, O=ORG, OU=ORGUNIT, CN=RootCA",
		canonicalizeOpenSSLOutput(actual[0].issuer),
	)

	testutils.AssertEquals(t, "Wrong issuer hash", "e96ab651", actual[0].issuerHash)
	testutils.AssertTrue(t, "CA shouldn't be root", !actual[0].isRoot)
	testutils.AssertTrue(t, "Should be a CA", actual[0].isCa)

	testutils.AssertEquals(t, "Wrong subject key id",
		"62:00:25:E4:EE:70:E5:37:2D:1E:9E:AE:4E:B7:3E:FC:62:08:BF:27", actual[1].subjectKeyID,
	)

	testutils.AssertEquals(t, "Wrong auth key id",
		"6E:6D:4B:35:22:23:3E:13:18:A5:93:61:0E:9C:BE:1E:D2:B8:1B:D4", actual[0].authKeyID,
	)
}

// canonicalizeOpenSSLOutput standardizes openSSL test output across its versions.
func canonicalizeOpenSSLOutput(value string) string {
	return strings.ReplaceAll(value, " = ", "=")
}

func TestOrderCas(t *testing.T) {
	chain := types.CaChain{
		Root:         "testdata/chain1/root-ca.crt",
		Intermediate: []string{"testdata/chain1/intermediate-ca.crt"},
	}
	server := types.SSLPair{Cert: "testdata/chain1/server.crt", Key: "testdata/chain1/server.key"}

	certs, rootCa, err := OrderCas(&chain, &server)
	testutils.AssertNoError(t, "error not nil", err)
	ordered := strings.Split(string(certs), "-----BEGIN CERTIFICATE-----\n")

	testutils.AssertEquals(t, "Found unknown content before first certificate", "", ordered[0])
	onlyCerts := ordered[1:]

	expected := []struct {
		Begin string
		End   string
	}{
		{Begin: "MIIEdDCCA1ygAwIBAgIUZ2P1Ka9Eun", End: "JtS8rmkQpYyJciifX0PxYzTg=="},
		{Begin: "MIIETzCCAzegAwIBAgIUZ2P1Ka9Eun", End: "s3DjcCbkzyTUCKh9Po4\nmoUf"},
		{Begin: "MIIEXjCCA0agAwIBAgIUZ2P1Ka9Eunnv3dy/", End: "nrUN5m7Y0taw4qrOVOZRmGXu"},
	}

	// Do not count the empty first item
	testutils.AssertEquals(t, "Wrong number of certificates in the chain", len(expected), len(onlyCerts))

	for i, data := range expected {
		testutils.AssertTrue(t, "Invalid certificate #"+string(rune('0'+i)),
			strings.HasPrefix(onlyCerts[i], data.Begin) &&
				strings.HasSuffix(onlyCerts[i], data.End+"\n-----END CERTIFICATE-----\n"))
	}

	rootCert := string(rootCa)
	testutils.AssertTrue(t, "Invalid root CA certificate",
		strings.HasPrefix(rootCert, "-----BEGIN CERTIFICATE-----\nMIIEVjCCAz6gAwIBAgIUSZYESIXLDe") &&
			strings.HasSuffix(rootCert, "5c7cfxV\nkABuj9PJxnNnFQ==\n-----END CERTIFICATE-----\n"))
}

func TestOrderCasMissingIntermediate(t *testing.T) {
	chain := types.CaChain{Root: "testdata/chain1/root-ca.crt"}
	server := types.SSLPair{Cert: "testdata/chain1/server.crt", Key: "testdata/chain1/server.key"}

	_, _, err := OrderCas(&chain, &server)
	testutils.AssertError(t, "TeamCA (hash: 85a51924)", err)

	// With TeamCA present, the missing issuer is now its parent, OrgCa.
	intermediates, err := readCertificates("testdata/chain1/intermediate-ca.crt")
	if err != nil || len(intermediates) != 2 {
		t.Fatalf("Expected two intermediate certificates, got %d (error: %v)", len(intermediates), err)
	}
	teamCA := path.Join(t.TempDir(), "team-ca.crt")
	testutils.WriteFile(t, teamCA, string(intermediates[1].content))
	chain.Intermediate = []string{teamCA}

	_, _, err = OrderCas(&chain, &server)
	testutils.AssertError(t, "OrgCa (hash: 3efc51a5)", err)
}

func TestFindServerCertificate(t *testing.T) {
	certsList, err := readCertificates("testdata/chain2/spacewalk.crt")
	testutils.AssertNoError(t, "error not nil", err)

	actual, err := findServerCert(certsList)

	testutils.AssertNoError(t, "Expected to find a certificate", err)
	testutils.AssertEquals(t, "Wrong subject hash", "78b716a6", actual.subjectHash)
}

// Test a CA chain with all the chain in the server certificate file.
func TestOrderCasChain2(t *testing.T) {
	chain := types.CaChain{Root: "testdata/chain2/RHN-ORG-TRUSTED-SSL-CERT", Intermediate: []string{}}
	server := types.SSLPair{Cert: "testdata/chain2/spacewalk.crt", Key: "testdata/chain2/spacewalk.key"}

	certs, rootCa, err := OrderCas(&chain, &server)
	testutils.AssertNoError(t, "error not nil", err)

	ordered := strings.Split(string(certs), "-----BEGIN CERTIFICATE-----\n")

	testutils.AssertEquals(t, "Found unknown content before first certificate", "", ordered[0])
	onlyCerts := ordered[1:]

	expected := []struct {
		Begin string
		End   string
	}{
		{Begin: "MIIEejCCA2KgAwIBAgIUEbWzxg57E", End: "Ur+fgZpBNvbkjD8b+S0ECQA6Dg=="},
		{Begin: "MIIETzCCAzegAwIBAgIUEbWzxg57E", End: "TT2Sljt0YfkmWfdXA\nwOUt"},
		{Begin: "MIIEXjCCA0agAwIBAgIUEbWzxg57E", End: "ivyvRvlwCUNstG6u8Y7IxHHn"},
	}

	// Do not count the empty first item
	testutils.AssertEquals(t, "Wrong number of certificates in the chain", len(expected), len(onlyCerts))

	for i, data := range expected {
		testutils.AssertTrue(t, "Invalid certificate #"+string(rune('0'+i)),
			strings.HasPrefix(onlyCerts[i], data.Begin) &&
				strings.HasSuffix(onlyCerts[i], data.End+"\n-----END CERTIFICATE-----\n"))
	}

	rootCert := string(rootCa)
	testutils.AssertTrue(t, "Invalid root CA certificate",
		strings.HasPrefix(rootCert, "-----BEGIN CERTIFICATE-----\nMIIEVjCCAz6gAwIBAgIUA12e94NK") &&
			strings.HasSuffix(rootCert, "AQKotV5y5qBInw==\n-----END CERTIFICATE-----\n"))
}

func TestGetRsaKey(t *testing.T) {
	key := testutils.ReadFile(t, "testdata/RootCA.key")
	actual := string(GetRsaKey(key, "secret"))

	// This is what new openssl would generate
	matchingPKCS8 := strings.HasPrefix(actual, "-----BEGIN PRIVATE KEY-----\nMIIEugIBADANBgkqhkiG9w0BAQEFAAS") &&
		strings.HasSuffix(actual, "DKY9SmW6QD+RJwbMc4M=\n-----END PRIVATE KEY-----\n")

	// This is what older openssl would generate
	matchingPKCS1 := strings.HasPrefix(actual, "-----BEGIN RSA PRIVATE KEY-----\nMIIEoAIBAAKCAQEArqQvTR0") &&
		strings.HasSuffix(actual, "+3i4RXV4XtWHzmQymPUplukA/kScGzHOD\n-----END RSA PRIVATE KEY-----\n")

	testutils.AssertTrue(t, "Unexpected generated RSA key: "+actual, matchingPKCS1 || matchingPKCS8)
}

func TestCheckKey(t *testing.T) {
	type testData struct {
		name string
		file string
		err  string
	}

	testCases := []testData{
		{
			name: "encrypted RootCA key",
			file: "testdata/RootCA.key",
			err:  "Invalid SSL key, it is probably encrypted",
		},
		{
			name: "valid server key",
			file: "testdata/chain1/server.key",
			err:  "",
		},
	}

	for _, testCase := range testCases {
		t.Run(testCase.name, func(t *testing.T) {
			err := CheckKey(testCase.file)
			testutils.AssertError(t, testCase.err, err)
		})
	}
}

func TestVerifyHostname(t *testing.T) {
	chain := types.CaChain{
		Root:         "testdata/chain1/root-ca.crt",
		Intermediate: []string{"testdata/chain1/intermediate-ca.crt"},
	}
	server := types.SSLPair{Cert: "testdata/chain1/server.crt", Key: "testdata/chain1/server.key"}

	certs, rootCa, err := OrderCas(&chain, &server)
	testutils.AssertNoError(t, "Ordering certificate chain shouldn't have raised an error", err)

	dir, err := os.MkdirTemp("", "tools-tests")
	defer func() {
		os.RemoveAll(dir)
	}()
	testutils.AssertNoError(t, "Creating a temporary directory shouldn't fail", err)

	tmpca := path.Join(dir, "ca.crt")
	tmpcert := path.Join(dir, "srv.crt")

	testutils.WriteFile(t, tmpca, string(rootCa))
	testutils.WriteFile(t, tmpcert, string(certs))

	// openssl verifies time by default and our test certificates are never updated and expired.
	nochecktime = true
	err = VerifyHostname(tmpca, tmpcert, "failed.fqdn")
	testutils.AssertError(t, "hostname mismatch", err)

	err = VerifyHostname(tmpca, tmpcert, "test.example.com")
	testutils.AssertNoError(t, "Unexpected error", err)
}

func TestSHA256Fingerprints(t *testing.T) {
	bundle, err := os.ReadFile("testdata/chain1/intermediate-ca.crt")
	testutils.AssertNoError(t, "error reading the bundle", err)

	fingerprints, err := SHA256Fingerprints(bundle)
	testutils.AssertNoError(t, "error not nil", err)
	testutils.AssertEquals(t, "Didn't get the expected fingerprint count", 2, len(fingerprints))
	testutils.AssertEquals(t, "Wrong first certificate fingerprint",
		"04:5B:D9:B7:4C:8A:B7:77:66:8E:53:1C:B2:5C:F3:64:55:51:41:30:5D:A3:A7:A8:54:86:23:BC:47:51:3E:27",
		fingerprints[0])
	testutils.AssertEquals(t, "Wrong second certificate fingerprint",
		"7C:30:C7:12:03:64:D0:B3:FF:AA:B2:7C:1E:F1:E9:60:75:C8:A7:81:63:F0:6D:E9:EB:88:D6:2E:F2:32:B2:69",
		fingerprints[1])
}
