package tracker

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"agentflow/internal/domain"
	"agentflow/internal/repo"
)

func TestGitHubSSHRepositoryReadsIssuesByHostingIdentity(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.PutUser(domain.User{LoginName: "ssh-owner"}); err != nil {
		t.Fatal(err)
	}
	owner, _ := st.UserByLoginName("ssh-owner")
	const token = "ssh-owner-github-api-token"
	if err := st.SaveGitHTTPCredential(owner.ID, "", domain.GitHTTPCredentialSecret{
		GitHTTPCredential: domain.GitHTTPCredential{Name: "GitHub", Host: "github.com", Platform: domain.GitPlatformGitHub},
		Token:             token,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutProject(domain.Project{ID: "ssh-project", Name: "SSH project", OwnerID: owner.ID}); err != nil {
		t.Fatal(err)
	}
	repository := domain.Repository{
		ID:            "ssh-github",
		ProjectID:     "ssh-project",
		Provider:      domain.RepositoryProviderSSH,
		Name:          "repo",
		CloneURL:      "git@github.com:example/repo.git",
		DefaultBranch: "main",
	}
	if err := st.PutRepository(repository); err != nil {
		t.Fatal(err)
	}

	requested := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requested++
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("GitHub saw Authorization %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[
			{"id":10,"number":2,"title":"Remote issue","body":"brief","state":"open","html_url":"https://github.com/example/repo/issues/2"},
			{"id":11,"number":3,"title":"A pull request","pull_request":{},"html_url":"https://github.com/example/repo/pull/3"}
		]`))
	}))
	defer srv.Close()

	s := NewService()
	s.ConfigureWithStore(domain.SyncConfig{}, st)
	s.githubAPIBase = srv.URL
	if n, err := s.pullGitHubIssues(st, repository); err != nil || n != 1 {
		t.Fatalf("SSH GitHub import = %d, %v", n, err)
	}
	if issue, ok := st.Issue("gh-ssh-github-2"); !ok || issue.Source != "github" || issue.Title != "Remote issue" {
		t.Fatalf("imported issue = %+v, %v", issue, ok)
	}
	if _, ok := st.Issue("gh-ssh-github-3"); ok {
		t.Fatal("GitHub pull requests must not be imported as issues")
	}
	if requested == 0 {
		t.Fatal("the GitHub adapter never called GitHub")
	}

	// The periodic pull chooses the adapter from hosting identity, not from
	// provider=ssh. The second read is idempotent.
	platform, _ := st.Project("platform")
	platform.TAPDWorkspaceID, platform.TAPDIterationID = "", ""
	if err := st.PutProject(platform); err != nil {
		t.Fatal(err)
	}
	if err := s.PullAll(st); err != nil {
		t.Fatalf("PullAll: %v", err)
	}
	if issue, ok := st.Issue("gh-ssh-github-2"); !ok || issue.Title != "Remote issue" {
		t.Fatalf("issue after PullAll = %+v, %v", issue, ok)
	}
}

// TestLegacyGitHubRowWithBrowseWebURLStillSyncs restores the base behavior for
// rows whose web URL points at a branch page and whose project id differs only
// by case.
func TestLegacyGitHubRowWithBrowseWebURLStillSyncs(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.PutUser(domain.User{LoginName: "legacy-owner"}); err != nil {
		t.Fatal(err)
	}
	owner, _ := st.UserByLoginName("legacy-owner")
	const token = "legacy-owner-github-api-token"
	if err := st.SaveGitHTTPCredential(owner.ID, "", domain.GitHTTPCredentialSecret{
		GitHTTPCredential: domain.GitHTTPCredential{Name: "GitHub", Host: "github.com", Platform: domain.GitPlatformGitHub},
		Token:             token,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutProject(domain.Project{ID: "legacy-project", Name: "Legacy project", OwnerID: owner.ID}); err != nil {
		t.Fatal(err)
	}
	repository := domain.Repository{
		ID: "legacy-github", ProjectID: "legacy-project", Provider: "github",
		GongfengProjectID: "github:Example/Repo",
		CloneURL:          "https://github.com/example/repo",
		WebURL:            "https://github.com/example/repo/tree/main",
		DefaultBranch:     "main",
	}
	if err := st.PutRepository(repository); err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer "+token {
			t.Errorf("GitHub saw Authorization %q", r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[{"id":20,"number":7,"title":"Legacy issue","body":"brief","state":"open","html_url":"https://github.com/example/repo/issues/7"}]`))
	}))
	defer srv.Close()

	s := NewService()
	s.ConfigureWithStore(domain.SyncConfig{}, st)
	s.githubAPIBase = srv.URL
	platform, _ := st.Project("platform")
	platform.TAPDWorkspaceID, platform.TAPDIterationID = "", ""
	if err := st.PutProject(platform); err != nil {
		t.Fatal(err)
	}
	if err := s.PullAll(st); err != nil {
		t.Fatalf("PullAll: %v", err)
	}
	if issue, ok := st.Issue("gh-legacy-github-7"); !ok || issue.Title != "Legacy issue" {
		t.Fatalf("legacy row pulled issue = %+v, %v", issue, ok)
	}
}

func TestCodeupSSHRepositoryNeverAutoSyncs(t *testing.T) {
	st, err := repo.OpenTest()
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(st.Close)
	if err := st.PutProject(domain.Project{ID: "codeup-project", Name: "Codeup project", OwnerID: 1}); err != nil {
		t.Fatal(err)
	}
	if err := st.PutRepository(domain.Repository{
		ID:            "codeup-repo",
		ProjectID:     "codeup-project",
		Provider:      domain.RepositoryProviderSSH,
		Name:          "repo",
		CloneURL:      "git@codeup.aliyun.com:group/repo.git",
		DefaultBranch: "master",
	}); err != nil {
		t.Fatal(err)
	}

	requests := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requests++
		w.WriteHeader(http.StatusInternalServerError)
	}))
	defer srv.Close()
	s := NewService()
	s.ConfigureWithStore(domain.SyncConfig{}, st)
	s.githubAPIBase = srv.URL
	platform, _ := st.Project("platform")
	platform.TAPDWorkspaceID, platform.TAPDIterationID = "", ""
	if err := st.PutProject(platform); err != nil {
		t.Fatal(err)
	}
	if err := s.PullAll(st); err != nil {
		t.Fatalf("PullAll with a Codeup repository: %v", err)
	}
	if requests != 0 {
		t.Fatalf("Codeup repository auto-called the GitHub API %d times", requests)
	}
	if issue, ok := st.Issue("gh-codeup-repo-2"); ok {
		t.Fatalf("Codeup repository imported a GitHub issue: %+v", issue)
	}
}
