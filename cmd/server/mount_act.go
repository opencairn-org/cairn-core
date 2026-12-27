package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/uuid"

	cairnv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/v1"
	workerv1 "github.com/opencairn-org/cairn-core/gen/proto/cairn/worker/v1"
	"github.com/opencairn-org/cairn-core/internal/adapter/primary/rest"
	"github.com/opencairn-org/cairn-core/internal/domain"
	"github.com/opencairn-org/cairn-core/internal/fileimport"
	"github.com/opencairn-org/cairn-core/internal/port"
	"github.com/opencairn-org/cairn-core/internal/usecase/activity"
	"github.com/opencairn-org/cairn-core/internal/usecase/athlete"
	"github.com/opencairn-org/cairn-core/internal/usecase/instance"
)

// mountAct mounts the activity write endpoints: imports, source actions and
// previews, the manage page, merge overrides and policies, the athlete
// profile and the metric store.
func mountAct(mux *http.ServeMux, app *App, logger *slog.Logger) {
	auth := restAuth(app)
	(&rest.ImportHandlers{Auth: auth, Imports: actImports(app, logger), Pipeline: app.Pipeline, Log: logger}).Mount(mux)
	(&rest.ActivitySourceHandlers{
		Auth: auth, Actions: app.SourceActions, Blobs: app.BlobStore,
		Reimporter: newSourceReimporter(app, logger), Log: logger,
	}).Mount(mux)
	if app.SourcePreviews != nil {
		(&rest.SourcePreviewHandlers{Auth: auth, Previews: app.SourcePreviews, Committer: &previewCommitter{app: app, logger: logger}}).Mount(mux)
	}
	(&rest.ActivityManageHandlers{Auth: auth, Actions: app.SourceActions, Details: app.Details, Pipeline: app.Pipeline, Log: logger}).Mount(mux)
	if app.FieldOverrides != nil {
		pins := &activity.FieldPins{Activities: app.Activities, Overrides: app.FieldOverrides, Remerge: app.Pipeline, Log: logger}
		(&rest.MergeOverrideHandlers{Auth: auth, Actions: app.SourceActions, Pins: pins, Links: app.SourceLinks, Log: logger}).Mount(mux)
	} else {
		logger.Info("merge-overrides api not mounted: field override repo not wired")
	}
	var policies *instance.MergePolicies
	if app.UserSettings != nil {
		policies = &instance.MergePolicies{Settings: app.UserSettings}
		(&rest.MergePolicyHandlers{Auth: auth, Policies: policies, Defaults: app.MergeDefaults, Log: logger}).Mount(mux)
	}
	if app.AthleteProfiles != nil {
		profile := &athlete.Profile{
			Repo: app.AthleteProfiles, Activities: app.Activities, Recompute: app.RecomputeActivity,
			TrainingLoad: app.ComputeTrainingLoad, Log: logger,
		}
		(&rest.AthleteHandlers{Auth: auth, Profile: profile}).Mount(mux)
	}
	if app.MetricStore != nil {
		(&rest.MetricHandlers{Auth: auth, Store: app.MetricStore, Policies: policies}).Mount(mux)
	}
	logger.Info("activity write endpoints mounted")
}

// actImports is the quota-gated import use case over the worker ingest path.
func actImports(app *App, logger *slog.Logger) *activity.Imports {
	imp := &activity.Imports{
		Ingest: &actIngester{app: app, logger: logger}, Gear: app.Gear,
		Activities: app.Activities, Recompute: app.RecomputeActivity, Log: logger,
	}
	if app.Quotas != nil {
		imp.Quota = app.QuotaViews
	}
	return imp
}

// uploadAPI is the Connect UploadActivity ingester; it shares the REST gate.
type uploadAPI struct {
	app    *App
	logger *slog.Logger
}

var _ port.UploadIngester = (*uploadAPI)(nil)

func (h *uploadAPI) IngestUpload(ctx context.Context, in port.UploadInput) (port.UploadResult, error) {
	return actImports(h.app, h.logger).IngestUpload(ctx, in)
}

// actIngester feeds user imports through ingestActivityEvent as a synthetic
// worker result (port.ImportIngester).
type actIngester struct {
	app    *App
	logger *slog.Logger
}

var _ port.ImportIngester = (*actIngester)(nil)

// IngestFile ingests under provider "upload" with the content hash as
// external id, so a re-upload dedups and refreshes; then archives the original.
// A multisport file yields one source per leg: the first keeps the bare hash
// (a file uploaded before legs were split converts in place), the others
// append "#<leg>", and all share the group "upload:<hash>". Each leg is its
// own transaction; a failure part-way leaves the earlier legs, and uploading
// the same bytes again completes the set.
func (g *actIngester) IngestFile(ctx context.Context, in port.UploadInput) (port.UploadResult, error) {
	legs, err := fileimport.Parse(in.Filename, in.Raw)
	if err != nil {
		return port.UploadResult{}, port.NewActionError(port.ActionErrorInvalid, "parse failed: "+err.Error())
	}
	if err := uploadLegsFitQuota(legs, in.QuotaRemaining); err != nil {
		return port.UploadResult{}, err
	}
	sum := sha256.Sum256(in.Raw)
	hash := hex.EncodeToString(sum[:16])
	if g.app.ActivityEvents != nil {
		g.app.ActivityEvents.Publish(domain.NewActivityEvent(domain.ActivityEventImportStarted, in.UserID, "activity.import_started").
			With("provider", "upload").With("filename", in.Filename))
	}
	jr := &workerv1.JobResult{WorkerName: "file-upload", WorkerVersion: "1.0"}
	var res port.UploadResult
	var rawKey string
	for i, leg := range legs {
		externalID := hash
		if i > 0 {
			externalID = fmt.Sprintf("%s#%d", hash, i+1)
		}
		if len(legs) > 1 {
			leg.Payload.MultisportGroup = "upload:" + hash
		}
		ev := &workerv1.ImportedActivity{
			Ref:     &workerv1.ExternalRef{UserId: in.UserID.String(), Provider: "upload", ExternalId: externalID},
			Payload: leg.Payload,
			Stream:  leg.Stream,
		}
		out, err := ingestActivityEvent(ctx, g.app, g.logger, jr, ev)
		if err != nil {
			g.logger.Error("upload ingest failed", "user_id", in.UserID, "file", in.Filename, "leg", i+1, "legs", len(legs), "error", err)
			return port.UploadResult{}, fmt.Errorf("ingest: %w", err)
		}
		rawKey = g.archiveRaw(ctx, in, out.SourceID, rawKey)
		res.Legs = append(res.Legs, port.UploadLeg{ActivityID: out.ActivityID, SourceID: out.SourceID, Action: string(out.Action)})
	}
	res.ActivityID, res.SourceID, res.Action = res.Legs[0].ActivityID, res.Legs[0].SourceID, res.Legs[0].Action
	return res, nil
}

// uploadLegsFitQuota refuses a multisport file whose countable legs exceed the
// remaining quota. A single activity is the caller's gate.
func uploadLegsFitQuota(legs []fileimport.Leg, remaining *int) error {
	if remaining == nil || len(legs) < 2 {
		return nil
	}
	need := 0
	for _, leg := range legs {
		if leg.Payload.GetType() != cairnv1.ActivityType_ACTIVITY_TYPE_TRANSITION {
			need++
		}
	}
	if need > *remaining {
		return port.NewActionError(port.ActionErrorQuota,
			fmt.Sprintf("this file holds %d activities but your quota has room for %d", need, *remaining))
	}
	return nil
}

// archiveRaw records the original file on the source (best-effort: the
// activity is already ingested) and returns its key. A presigned upload
// already lives under in.RawBlobKey; otherwise the first leg stores the bytes
// and the other legs of the file reference the same object (shared).
func (g *actIngester) archiveRaw(ctx context.Context, in port.UploadInput, sourceID domain.SourceID, shared string) string {
	if g.app.BlobStore == nil {
		return ""
	}
	ext := fileimport.Ext(in.Filename)
	ct := fileimport.ContentType(ext)
	key := in.RawBlobKey
	if key == "" {
		key = shared
	}
	if key == "" {
		key = fmt.Sprintf("raw/%s/%s%s", in.UserID.String(), sourceID.String(), ext)
		if err := g.app.BlobStore.Put(ctx, key, in.Raw, ct); err != nil {
			g.logger.Warn("archive raw upload failed", "source_id", sourceID, "error", err)
			return ""
		}
	}
	if err := g.app.Activities.SetSourceRawBlob(ctx, sourceID, key, ct, int64(len(in.Raw))); err != nil {
		g.logger.Warn("record raw blob ref failed", "source_id", sourceID, "error", err)
	}
	return key
}

func (g *actIngester) ValidateManual(in port.ManualActivity) error {
	if _, err := fileimport.Manual(in); err != nil {
		return port.NewActionError(port.ActionErrorInvalid, err.Error())
	}
	return nil
}

// IngestManual ingests under provider "manual" with a fresh external id, so
// each submission is a new activity.
func (g *actIngester) IngestManual(ctx context.Context, in port.ManualActivity) (port.UploadResult, error) {
	payload, err := fileimport.Manual(in)
	if err != nil {
		return port.UploadResult{}, port.NewActionError(port.ActionErrorInvalid, err.Error())
	}
	jr := &workerv1.JobResult{WorkerName: "manual-entry", WorkerVersion: "1.0"}
	ev := &workerv1.ImportedActivity{
		Ref:     &workerv1.ExternalRef{UserId: in.UserID.String(), Provider: "manual", ExternalId: uuid.NewString()},
		Payload: payload,
	}
	out, err := ingestActivityEvent(ctx, g.app, g.logger, jr, ev)
	if err != nil {
		return port.UploadResult{}, err
	}
	return port.UploadResult{ActivityID: out.ActivityID, SourceID: out.SourceID, Action: string(out.Action)}, nil
}
