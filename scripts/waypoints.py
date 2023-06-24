import os
import sys
import glob
import subprocess
import re

# Recusively search for all git repositories in ~/repos
# The repositories are usually stored using their real web link in a overarching folder "gitlab.com", "github.com", etc.
"""
gitlab.com/corewire/k8s/deployments/forward-auth-recycle
gitlab.com/corewire/k8s/deployments/matomo
gitlab.com/corewire/k8s/deployments/forward-auth
gitlab.com/corewire/images/corebill
gitlab.com/corewire/k8s/deployments/matrix-client
gitlab.com/corewire/k8s/deployments/jitsi
gitlab.com/corewire/k8s/deployments/matrix-homeserver
gitlab.com/corewire/k8s/deployments/gitlab-runner
gitlab.com/corewire/k8s/deployments/keycloak
gitlab.com/corewire/k8s/deployments/sonarqube
gitlab.com/corewire/k8s/deployments/wikijs
gitlab.com/corewire/images/tools
gitlab.com/corewire/docker-labs-corewire-de
"""

# Get all git repositories in ~/repos
def get_git_repos():
    repos = []
    for root, dirs, files in os.walk(os.path.expanduser("~/repos")):
        for dir in dirs:
            if dir == ".git":
                repos.append(root)
    return repos

def generate_alias_name(git_server, path_to_repo):
    alias_name = "wp-" + git_server + "-" + path_to_repo
    for char in ["/", "$", "`", "=", '"', "."]:
        alias_name = alias_name.replace(char, "-")
    return alias_name

if __name__ == '__main__':
    repos = get_git_repos()
    aliases = []
    for repo_full_path in repos:
        # Remove the ~/repos/ part from the path
        repo = repo_full_path.replace(os.path.expanduser("~/repos/"), "")
        # We assume that the first part of the path is the git server
        # e.g. gitlab.com/corewire/k8s/deployments/forward-auth-recycle
        git_server, path_to_repo = repo.split("/")[0], "/".join(repo.split("/")[1:])
        # We will now create an bash alias for each repository, so we can easily navigate to them. e.g.: wp-gitlab-com-corewire-k8s-deployments-forward-auth-recycle -> pushd ~/repos/gitlab.com/corewire/k8s/deployments/forward-auth-recycle
        alias_name = generate_alias_name(git_server, path_to_repo)
        alias = f'alias {alias_name}="pushd ~/repos/{repo_full_path}"'
        aliases.append(alias)
        #print(alias)
    with open(os.path.expanduser("~/repos/.waypoints"), "w") as f:
        f.write("\n".join(aliases))






