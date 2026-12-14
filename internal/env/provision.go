package env

import "context"

// ProvisionStage identifies the work a provider is currently performing.
type ProvisionStage string

const (
	ProvisionPrepare      ProvisionStage = "prepare"
	ProvisionPrepareImage ProvisionStage = "prepare_image"
	ProvisionDownload     ProvisionStage = "download"
	ProvisionVerify       ProvisionStage = "verify"
	ProvisionCopyDisk     ProvisionStage = "copy_disk"
	ProvisionCreate       ProvisionStage = "create"
	ProvisionInstall      ProvisionStage = "install"
	ProvisionConfigure    ProvisionStage = "configure"
	ProvisionBoot         ProvisionStage = "boot"
	ProvisionDesktop      ProvisionStage = "desktop"
)

type provisionStageKey struct{}

func WithProvisionReporter(ctx context.Context, report func(ProvisionStage)) context.Context {
	return context.WithValue(ctx, provisionStageKey{}, report)
}

// ReportProvisionStage is a no-op outside of environment provisioning.
func ReportProvisionStage(ctx context.Context, stage ProvisionStage) {
	if report, ok := ctx.Value(provisionStageKey{}).(func(ProvisionStage)); ok {
		report(stage)
	}
}
