package main

import (
	"context"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"

	"github.com/google/go-github/v57/github"
	"golang.org/x/oauth2"
	"golang.org/x/sync/errgroup"
)

const (
	BackupDir   = "./backup"
	Concurrency = 10
)

func main() {
	token := os.Getenv("GITHUB_TOKEN")
	if token == "" {
		log.Fatal("GITHUB_TOKEN is required")
	}
	fmt.Println("TOKEN:", token)

	ctx := context.Background()
	client := newGitHubClient(ctx, token)

	fmt.Println("Fetching repository list...")
	repos, err := fetchAllRepos(ctx, client)
	if err != nil {
		log.Fatalf("Failed to fetch repositories: %v", err)
	}

	fmt.Printf("Found %d repositories. Starting mirror...\n", len(repos))

	if err := os.MkdirAll(BackupDir, 0755); err != nil {
		log.Fatalf("Failed to create backup dir: %v", err)
	}

	if err := processRepos(repos, token); err != nil {
		log.Fatalf("Process failed: %v", err)
	}

	fmt.Println("Done.")
}

func newGitHubClient(ctx context.Context, token string) *github.Client {
	ts := oauth2.StaticTokenSource(&oauth2.Token{AccessToken: token})
	tc := oauth2.NewClient(ctx, ts)
	return github.NewClient(tc)
}

func fetchAllRepos(ctx context.Context, client *github.Client) ([]*github.Repository, error) {
	var allRepos []*github.Repository
	opts := &github.RepositoryListByAuthenticatedUserOptions{
		Type:        "all",
		ListOptions: github.ListOptions{PerPage: 100},
	}

	for {
		repos, resp, err := client.Repositories.ListByAuthenticatedUser(ctx, opts)
		if err != nil {
			return nil, err
		}
		allRepos = append(allRepos, repos...)
		if resp.NextPage == 0 {
			break
		}
		opts.Page = resp.NextPage
	}
	return allRepos, nil
}

func processRepos(repos []*github.Repository, token string) error {
	jobs := make(chan *github.Repository, len(repos))
	var g errgroup.Group

	for range make([]int, Concurrency) {
		g.Go(func() error {
			for repo := range jobs {
				if err := mirrorRepo(repo, token); err != nil {
					log.Printf("ERROR [%s]: %v", *repo.Name, err)
				}
			}
			return nil
		})
	}

	for _, repo := range repos {
		jobs <- repo
	}
	close(jobs)

	return g.Wait()
}

func mirrorRepo(repo *github.Repository, token string) error {
	repoName := *repo.Name
	targetPath := filepath.Join(BackupDir, repoName+".git")

	cloneURL := *repo.CloneURL
	authURL := strings.Replace(cloneURL, "https://", fmt.Sprintf("https://%s@", token), 1)

	if _, err := os.Stat(targetPath); !os.IsNotExist(err) {
		fmt.Printf("Updating: %s\n", repoName)
		cmd := exec.Command("git", "remote", "update")
		cmd.Dir = targetPath
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git update failed: %s", string(output))
		}
	} else {
		fmt.Printf("Mirroring: %s\n", repoName)
		cmd := exec.Command("git", "clone", "--mirror", authURL, targetPath)
		if output, err := cmd.CombinedOutput(); err != nil {
			return fmt.Errorf("git clone failed: %s", string(output))
		}
	}
	return nil
}
