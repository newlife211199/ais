package ais

import "ais/core"

type (
	profile           = core.Profile
	state             = core.State
	store             = core.Store
	adapter           = core.Adapter
	quotaBucket       = core.QuotaBucket
	quotaGroup        = core.QuotaGroup
	discoveredAccount = core.DiscoveredAccount
	usageTarget       = core.UsageTarget
	usageResult       = core.UsageResult
)

var (
	agySlotPattern         = core.AgySlotPattern
	validName              = core.ValidName
	openStore              = core.OpenStore
	adapterFor             = core.AdapterFor
	findNative             = core.FindNative
	takeLock               = core.TakeLock
	privateDir             = core.PrivateDir
	scanInstalled          = core.ScanInstalled
	hasDiscovered          = core.HasDiscovered
	canLinkAgySlot         = core.CanLinkAgySlot
	discoverAccounts       = core.DiscoverAccounts
	parseAgyUsage          = core.ParseAgyUsage
	parseCodexUsage        = core.ParseCodexUsage
	parseAgyIdentity       = core.ParseAgyIdentity
	parseCodexIdentity     = core.ParseCodexIdentity
	parseClaudeIdentity    = core.ParseClaudeIdentity
	jwtEmailClaim          = core.JWTEmailClaim
	resolveDataDirIdentity = core.ResolveDataDirIdentity
	codexDataRoot          = core.CodexDataRoot
	agyDataRoot            = core.AgyDataRoot
	canonicalDir           = core.CanonicalDir
	atomicWrite            = core.AtomicWrite
	copyAsset              = core.CopyAsset
	execNative             = core.ExecNative
	envValue               = core.EnvValue
	validID                = core.ValidID
	knownProvider          = core.KnownProvider
)
