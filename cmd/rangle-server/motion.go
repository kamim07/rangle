package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"time"

	"github.com/Hosi121/rangle/internal/community"
	"github.com/Hosi121/rangle/internal/generation"
	"github.com/Hosi121/rangle/internal/publisher"
	"github.com/Hosi121/rangle/internal/takes"
)

// checkMotion refuses combinations in which the no-login demo could meet real
// accounts or real recordings.
func checkMotion(cfg config) error {
	accounts := cfg.CommunityStore != nil || cfg.CommunityMemory || cfg.FirestoreProject != ""
	if cfg.MotionDemo && (cfg.Motion || accounts || cfg.TakeStore != nil || cfg.GenerationFile != "" || cfg.GenerationService != nil || cfg.GenerationManagerURL != "") {
		return fmt.Errorf("the motion demo needs no login and must run alone, without accounts or generation")
	}
	if cfg.MotionDemoDir != "" && !cfg.MotionDemo {
		return fmt.Errorf("only the motion demo may keep the coordinates of recordings")
	}
	if cfg.Motion && !accounts {
		return fmt.Errorf("motion replay requires an account store")
	}
	return nil
}

// mountMotion adds the motion replay to the API. It returns nil when there can
// be no takes. With a database there can be some even while the feature is
// switched off, and deleting an organisation must still delete them.
func mountMotion(mux *http.ServeMux, app *application, cfg config, store community.Store, accounts *community.Handler, logger *slog.Logger) (*takes.Handler, error) {
	var service *takes.Handler
	var err error
	switch {
	case cfg.MotionDemo:
		service, err = newMotionDemo(mux, cfg.MotionDemoDir, logger)
	case cfg.Motion || cfg.FirestoreProject != "":
		service, err = newMotion(app, cfg, store, accounts, logger)
	}
	if err != nil {
		return nil, fmt.Errorf("start motion replay: %w", err)
	}
	if service != nil {
		app.closers = append(app.closers, service)
	}
	routes := takes.Unavailable()
	if cfg.Motion || cfg.MotionDemo {
		routes = service
	}
	mux.Handle(takes.StaffPattern, routes)
	mux.Handle(takes.PublicPattern, routes)
	return service, nil
}

func newMotion(app *application, cfg config, store community.Store, accounts *community.Handler, logger *slog.Logger) (*takes.Handler, error) {
	directory, ok := store.(community.PublisherStore)
	if !ok {
		return nil, fmt.Errorf("the account store has no organisations")
	}
	kept := cfg.TakeStore
	if kept == nil && cfg.FirestoreProject != "" {
		ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		database, err := takes.NewFirestoreStore(ctx, cfg.FirestoreProject, cfg.FirestoreDatabase)
		cancel()
		if err != nil {
			return nil, err
		}
		app.closers = append(app.closers, database)
		kept = database
	}
	if kept == nil {
		kept = takes.NewMemoryStore()
	}
	return takes.New(takes.Config{Store: kept, Staff: motionStaffAuthority(accounts), Active: activeOrganisation(directory), Logger: logger})
}

// motionStaffAuthority is the motion counterpart of generationStaffAuthority:
// the current session, organisation and staff member are read for each request.
func motionStaffAuthority(accounts *community.Handler) func(*http.Request) (*takes.Staff, error) {
	return func(r *http.Request) (*takes.Staff, error) {
		ctx, cancel := context.WithTimeout(r.Context(), 5*time.Second)
		defer cancel()
		identity, err := accounts.CurrentStaff(r.WithContext(ctx))
		if err != nil || identity == nil {
			return nil, err
		}
		return &takes.Staff{Account: identity.Account, Principal: identity.Principal, Member: identity.Record.Staff}, nil
	}
}

func activeOrganisation(directory community.PublisherStore) func(context.Context, publisher.ID) (bool, error) {
	return func(ctx context.Context, id publisher.ID) (bool, error) {
		account, err := directory.Publisher(ctx, id)
		if errors.Is(err, community.ErrNotFound) {
			return false, nil
		}
		return err == nil && account.Status == publisher.Active, err
	}
}

// takesCleanup deletes an organisation's takes before its generated media. The
// coordinator repeats this call until everything is gone, so a crash at any
// point is continued by the next one.
type takesCleanup struct {
	publisherCleanupManager
	takes interface {
		DeleteAccount(context.Context, publisher.ID, string) (bool, error)
	}
}

func withTakesCleanup(manager publisherCleanupManager, service *takes.Handler) publisherCleanupManager {
	if service == nil {
		return manager
	}
	return takesCleanup{manager, service}
}

func (c takesCleanup) StartPublisherDeletion(ctx context.Context, actor string, account publisher.ID, request string) (generation.PublisherLifecycle, error) {
	done, err := c.takes.DeleteAccount(ctx, account, actor)
	if err != nil {
		return generation.PublisherLifecycle{}, err
	}
	if !done {
		// The management page knows a fixed set of stages; this is the one it
		// describes as deleting recordings and models.
		return generation.PublisherLifecycle{Account: account, State: publisher.Deleting, RequestID: request, Stage: "objects"}, nil
	}
	return c.publisherCleanupManager.StartPublisherDeletion(ctx, actor, account, request)
}

// noMedia stands in for generation on a server that has none: nothing was ever
// generated for its organisations, so nothing of the kind is left to delete.
// That is not true for a server that shares its accounts with one that does
// generate; an organisation has to be deleted there.
type noMedia struct{}

func (noMedia) PublisherDeletionStatus(_ context.Context, _ string, account publisher.ID) (generation.PublisherLifecycle, error) {
	return generation.PublisherLifecycle{Account: account, State: publisher.Active}, nil
}

func (noMedia) StartPublisherDeletion(_ context.Context, _ string, account publisher.ID, request string) (generation.PublisherLifecycle, error) {
	return generation.PublisherLifecycle{Account: account, State: publisher.Deleted, RequestID: request, Stage: "complete"}, nil
}

// ---- trying the replay alone on one computer --------------------------------

var (
	demoAccount = publisher.Account{ID: "demo", Name: "お試し", Kind: "organization", Status: publisher.Active}
	demoMember  = publisher.StaffAccount{ID: "demo", PublisherAccountID: "demo", Username: "demo", Role: publisher.Administrator}
)

func newMotionDemo(mux *http.ServeMux, dir string, logger *slog.Logger) (*takes.Handler, error) {
	var tried func(takes.Trial)
	if dir != "" {
		if info, err := os.Stat(dir); err != nil || !info.IsDir() {
			return nil, fmt.Errorf("the directory for trials does not exist: %s", dir)
		}
		tried = func(t takes.Trial) {
			if err := keepTrial(dir, t); err != nil && logger != nil {
				logger.Error("motion trial not kept", "error", err)
			}
		}
	}
	mux.HandleFunc("GET /api/v1/publisher-auth/me", demoIdentity)
	if logger != nil {
		logger.Warn("motion demo without login: anyone who can use this computer can record and read; takes are lost when the server stops", "publisher_account_id", demoAccount.ID)
	}
	return takes.New(takes.Config{Store: takes.NewMemoryStore(), Staff: demoStaff, Active: demoActive, Logger: logger, Tried: tried})
}

// keepTrial writes a calculation into a directory of its own, readable only for
// the person who runs the demo. "rangle-motion solve" can repeat it from there.
func keepTrial(dir string, t takes.Trial) error {
	to := filepath.Join(dir, fmt.Sprintf("%s-%d", t.Finished.Format("20060102-150405.000"), t.Record))
	if err := os.Mkdir(to, 0o700); err != nil {
		return err
	}
	files := map[string][]byte{}
	for i, track := range t.Tracks {
		files[fmt.Sprintf("phone%d.rgk", i+1)] = track
	}
	notes := map[string]any{"stature_cm": t.Stature, "report": json.RawMessage("null")}
	if t.Err != nil {
		notes["refused"] = t.Err.Error()
	} else {
		files["standard-body.rgm"], notes["report"] = t.Motion, json.RawMessage(t.Report)
	}
	text, err := json.MarshalIndent(notes, "", "  ")
	if err != nil {
		return err
	}
	files["trial.json"] = append(text, '\n')
	for name, data := range files {
		if err := os.WriteFile(filepath.Join(to, name), data, 0o600); err != nil {
			return err
		}
	}
	return nil
}

// ownComputer also refuses a foreign host name that leads here, as a tunnel or
// a hostile page would use. Without a login the name is all that is left to check.
func ownComputer(r *http.Request) bool {
	host, _, err := net.SplitHostPort(r.Host)
	if err != nil {
		host = r.Host
	}
	ip := net.ParseIP(host)
	return host == "localhost" || ip != nil && ip.IsLoopback()
}

func demoStaff(r *http.Request) (*takes.Staff, error) {
	if !ownComputer(r) {
		return nil, nil
	}
	return &takes.Staff{Account: demoAccount, Member: demoMember,
		Principal: publisher.StaffPrincipal{PublisherAccountID: demoAccount.ID, StaffAccountID: demoMember.ID}}, nil
}

func demoActive(_ context.Context, id publisher.ID) (bool, error) { return id == demoAccount.ID, nil }

// demoIdentity has the shape of a real signed-in identity, so that a page needs
// no special case; "demo" lets it say that nothing is kept.
func demoIdentity(w http.ResponseWriter, r *http.Request) {
	var identity any
	if ownComputer(r) {
		identity = map[string]any{"account": demoAccount, "staff": map[string]any{
			"id": demoMember.ID, "username": demoMember.Username, "role": demoMember.Role, "disabled": false}}
	}
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	_ = json.NewEncoder(w).Encode(map[string]any{"identity": identity, "available": true, "demo": true})
}
