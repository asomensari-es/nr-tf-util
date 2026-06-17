// Package scanner orchestrates scanning one or more New Relic accounts.
// It runs all enabled Fetchers concurrently per account (bounded by the
// shared rate limiter) and collects results into ScanResults.
package scanner

import (
	"context"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/asomensari/nr-tf-scanner/internal/ratelimit"
	"github.com/asomensari/nr-tf-scanner/internal/resources"
)

// Options controls scanner behaviour.
type Options struct {
	// Skip is a set of Fetcher.Name() values to exclude from each scan.
	Skip map[string]bool
	// DryRun causes the scanner to operate normally but signals to callers
	// (e.g. the generator) that no files should be written.
	DryRun bool
}

// FetchResult carries the outcome of one Fetcher run.
type FetchResult struct {
	Name     string
	File     string
	Items    []resources.Resource
	Duration time.Duration
	Err      error
}

// Scanner scans New Relic accounts using the provided NerdGrapher and limiter.
type Scanner struct {
	ng      resources.NerdGrapher
	limiter *ratelimit.Limiter
	opts    Options
	out     io.Writer // progress output destination; nil = silent
}

// New creates a Scanner.
//   - ng is typically &nrClient.NerdGraph (satisfies resources.NerdGrapher).
//   - limiter is shared across all concurrent fetcher goroutines.
//   - out receives human-readable progress lines; pass io.Discard to silence.
func New(ng resources.NerdGrapher, limiter *ratelimit.Limiter, opts Options, out io.Writer) *Scanner {
	if out == nil {
		out = io.Discard
	}
	return &Scanner{ng: ng, limiter: limiter, opts: opts, out: out}
}

// ScanAccounts scans each account in sequence, running fetchers concurrently
// within each account. Results are returned in the same order as accounts.
func (s *Scanner) ScanAccounts(ctx context.Context, accounts []resources.Account) ([]*resources.ScanResult, error) {
	results := make([]*resources.ScanResult, 0, len(accounts))
	for _, acct := range accounts {
		res, err := s.scanOne(ctx, acct)
		if err != nil {
			return results, fmt.Errorf("account %d (%s): %w", acct.ID, acct.Name, err)
		}
		results = append(results, res)
	}
	return results, nil
}

// scanOne runs all enabled fetchers concurrently for a single account.
func (s *Scanner) scanOne(ctx context.Context, acct resources.Account) (*resources.ScanResult, error) {
	fetchers := resources.AllFetchers()
	result := resources.NewScanResult(acct)

	// Channel collects results from goroutines in completion order.
	ch := make(chan FetchResult, len(fetchers))
	var wg sync.WaitGroup

	for _, f := range fetchers {
		if s.opts.Skip[f.Name()] {
			continue
		}
		wg.Add(1)
		go func(f resources.Fetcher) {
			defer wg.Done()
			fr := s.runFetcher(ctx, f, acct.ID)
			ch <- fr
		}(f)
	}

	// Close channel once all goroutines finish.
	go func() {
		wg.Wait()
		close(ch)
	}()

	// Collect results. We buffer in a map then re-order to match AllFetchers().
	resultMap := make(map[string]FetchResult)
	for fr := range ch {
		resultMap[fr.Name] = fr
	}

	// Re-apply canonical order for deterministic output.
	for _, f := range fetchers {
		if s.opts.Skip[f.Name()] {
			continue
		}
		fr, ok := resultMap[f.Name()]
		if !ok {
			continue
		}
		if fr.Err != nil {
			result.Errors[fr.Name] = fr.Err
			fmt.Fprintf(s.out, "    %-36s ERROR: %v\n", fr.Name, fr.Err)
		} else {
			result.Add(fr.File, fr.Items)
			fmt.Fprintf(s.out, "    %-36s %4d\n", fr.Name, len(fr.Items))
		}
	}

	return result, nil
}

// runFetcher calls a single Fetcher, waiting for a rate-limiter token first.
func (s *Scanner) runFetcher(ctx context.Context, f resources.Fetcher, accountID int) FetchResult {
	fr := FetchResult{Name: f.Name(), File: f.OutputFile()}

	// Acquire a rate-limiter token before touching the API.
	if err := s.limiter.Wait(ctx); err != nil {
		fr.Err = fmt.Errorf("rate limiter: %w", err)
		return fr
	}

	start := time.Now()
	items, err := f.Fetch(ctx, s.ng, accountID)
	fr.Duration = time.Since(start)
	fr.Items = items
	fr.Err = err
	return fr
}
