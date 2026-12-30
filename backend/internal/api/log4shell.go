package api

import (
	"context"
	"crypto/sha1"
	"encoding/hex"
	"errors"
	"strings"

	"mcpanel/internal/mcversion"
)

// Log4Shell fix for Vanilla 1.7 to 1.18, as published by Mojang:
// https://www.minecraft.net/en-us/article/important-message--security-vulnerability-java-edition
// 1.18.1 and newer are fixed. The two config files are named by their SHA-1.
var (
	log4jOld = "https://launcher.mojang.com/v1/objects/4bb89a97a66f350bc9f73b3ca8509632682aea2e/log4j2_17-111.xml"
	log4jMid = "https://launcher.mojang.com/v1/objects/02937d122c86ce73319ef9975b58896fc1b491d1/log4j2_112-116.xml"
)

// log4jFix returns the Java argument a Vanilla version needs and, if any, the file it reads.
// The central version check decides which 1.x releases are affected; 26.x is not.
func log4jFix(version string) (arg, link string) {
	v := mcversion.Parse(version)
	if !v.Known || v.Major != 1 {
		return "", ""
	}
	switch {
	case v.AtLeast(7, 0) && v.Before(12, 0):
		return "-Dlog4j.configurationFile=log4j2_17-111.xml", log4jOld
	case v.AtLeast(12, 0) && v.Before(17, 0):
		return "-Dlog4j.configurationFile=log4j2_112-116.xml", log4jMid
	case v.AtLeast(17, 0) && v.Before(18, 1):
		return "-Dlog4j2.formatMsgNoLookups=true", ""
	}
	return "", ""
}

// log4jFile downloads and verifies the config file. No file means no server is created.
func log4jFile(ctx context.Context, agent, link string) (string, []byte, error) {
	parts := strings.Split(link, "/")
	if len(parts) < 2 || !trustedLink(link) {
		return "", nil, errors.New("refusing the Log4Shell fix from an unknown address")
	}
	b, err := fetch(ctx, agent, link, 64<<10)
	if err != nil {
		return "", nil, errors.New("could not download the Log4Shell security fix")
	}
	sum := sha1.Sum(b)
	if hex.EncodeToString(sum[:]) != parts[len(parts)-2] {
		return "", nil, errors.New("the Log4Shell security fix is damaged (checksum does not match)")
	}
	return parts[len(parts)-1], b, nil
}
