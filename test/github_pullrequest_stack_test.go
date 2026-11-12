package test

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"testing"

	"github.com/google/go-github/v93/github"
	"github.com/openshift-pipelines/pipelines-as-code/pkg/params/triggertype"
	tgithub "github.com/openshift-pipelines/pipelines-as-code/test/pkg/github"
	"github.com/openshift-pipelines/pipelines-as-code/test/pkg/payload"
	"github.com/openshift-pipelines/pipelines-as-code/test/pkg/repository"
	"github.com/openshift-pipelines/pipelines-as-code/test/pkg/scm"
	twait "github.com/openshift-pipelines/pipelines-as-code/test/pkg/wait"
	"github.com/tektoncd/pipeline/pkg/names"
	"gotest.tools/v3/assert"
)

func TestGithubPullRequestStack(t *testing.T) {
	testPullRequestStack(t, false)
}

func TestGithubWebhookPullRequestStack(t *testing.T) {
	testPullRequestStack(t, true)
}

// TestGithubPullRequestStack creates three chained PRs
// (main <- layer-1 <- layer-2 <- layer-3), waits for the initial PipelineRuns,
// deletes them, then creates a stack from the PRs and verifies that the stacked
// event triggers new PipelineRuns matched by a CEL expression on
// stack_target_branch.
func testPullRequestStack(t *testing.T, onWebhook bool) {
	ctx := context.Background()
	numberOfPRs := 3

	targetNS := names.SimpleNameGenerator.RestrictLengthWithRandomSuffix("pac-e2e-ns")
	_, runcnx, opts, ghcnx, err := tgithub.Setup(ctx, false, onWebhook)
	assert.NilError(t, err)

	repoinfo, resp, err := ghcnx.Client().Repositories.Get(ctx, opts.Organization, opts.Repo)
	assert.NilError(t, err)
	if resp != nil && resp.StatusCode == http.StatusNotFound {
		t.Errorf("Repository %s not found in %s", opts.Organization, opts.Repo)
	}

	err = tgithub.CreateCRD(ctx, t, repoinfo, runcnx, opts, ghcnx, targetNS)
	assert.NilError(t, err)

	// Create chained PRs: main <- layer-1 <- layer-2 <- layer-3
	// Each PR targets the previous layer's branch as its base.
	allPRTests := make([]tgithub.PRTest, 0, numberOfPRs)
	prBaseBranch := repoinfo.GetDefaultBranch()

	for i := 0; i < numberOfPRs; i++ {
		yamlFiles := map[string]string{
			".tekton/pipelinerun.yaml": "testdata/pipelinerun-stacked-pr.yaml",
		}
		entries, err := payload.GetEntries(yamlFiles, targetNS, repoinfo.GetDefaultBranch(), triggertype.PullRequest.String(), map[string]string{})
		assert.NilError(t, err)

		targetRefName := names.SimpleNameGenerator.RestrictLengthWithRandomSuffix("pac-e2e-stack")
		logmsg := fmt.Sprintf("Testing stacked PR %d/%d ns %s", i+1, numberOfPRs, targetNS)
		if onWebhook {
			logmsg = logmsg + " on webhook"
		}

		cloneURL, err := scm.MakeGitCloneURL(repoinfo.GetCloneURL(), "git", *ghcnx.Token)
		assert.NilError(t, err)
		scmOpts := scm.Opts{
			GitURL:        cloneURL,
			TargetRefName: targetRefName,
			BaseRefName:   prBaseBranch,
			WebURL:        repoinfo.GetHTMLURL(),
			Log:           runcnx.Clients.Log,
			CommitTitle:   logmsg,
		}

		scm.PushFilesToRefGit(t, &scmOpts, entries)
		branch, _, err := ghcnx.Client().Repositories.GetBranch(ctx, opts.Organization, opts.Repo, targetRefName, 1)
		assert.NilError(t, err)
		sha := branch.GetCommit().GetSHA()
		runcnx.Clients.Log.Infof("Commit %s has been created and pushed to %s", sha, branch.GetCommit().GetHTMLURL())

		prNumber, err := tgithub.PRCreate(ctx, runcnx, ghcnx, opts.Organization,
			opts.Repo, targetRefName, prBaseBranch, logmsg)
		assert.NilError(t, err)

		g := tgithub.PRTest{
			Cnx:           runcnx,
			Options:       opts,
			Provider:      ghcnx,
			TargetRefName: targetRefName,
			PRNumber:      prNumber,
			SHA:           sha,
			Logger:        runcnx.Clients.Log,
		}
		defer func() {
			if os.Getenv("TEST_NOCLEANUP") != "true" {
				_, _, err := ghcnx.Client().PullRequests.Edit(ctx,
					opts.Organization, opts.Repo, prNumber,
					&github.PullRequest{State: new("closed")},
				)
				assert.NilError(t, err)
				runcnx.Clients.Log.Infof("Closed PR %d", prNumber)
			}
		}()
		allPRTests = append(allPRTests, g)

		prBaseBranch = targetRefName
	}

	shas := make([]string, 0, len(allPRTests))
	for _, g := range allPRTests {
		shas = append(shas, g.SHA)
	}

	// Create stack from the chained PRs
	prNumbers := make([]int, 0, len(allPRTests))
	for _, g := range allPRTests {
		prNumbers = append(prNumbers, g.PRNumber)
	}
	stack, _, err := ghcnx.Client().PullRequests.CreateStack(ctx, opts.Organization, opts.Repo, github.PullRequestCreateStackRequest{
		PullRequests: prNumbers,
	})
	assert.NilError(t, err)
	runcnx.Clients.Log.Infof("Created stack %s with %d PRs", stack.GetURL(), len(stack.PullRequests))

	// Wait for stacked PipelineRuns
	stackedRuns, err := twait.UntilPipelineRunsFinished(ctx, runcnx.Clients, twait.Opts{
		Namespace:       targetNS,
		TargetSHA:       shas,
		MinNumberStatus: numberOfPRs,
		PollTimeout:     twait.DefaultTimeout,
	})
	assert.NilError(t, err)
	assert.Equal(t, len(stackedRuns), numberOfPRs)

	if os.Getenv("TEST_NOCLEANUP") != "true" {
		repository.NSTearDown(ctx, t, runcnx, targetNS)
	}
}
