// Package android contains the Android build tool: appkit.yml configuration,
// Gradle project generation, NDK compilation, toolchain doctor/install, and the
// embedded Gradle/Java host template (package com.malivvan.appkit).
package android

import "embed"

// templateFS is the embedded Gradle/Java template tree (template/).
//
//go:embed template
var templateFS embed.FS
