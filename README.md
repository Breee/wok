# onboarding

1. WSL installation   https://learn.microsoft.com/en-us/windows/wsl/install
1. Ubuntu 24 https://www.microsoft.com/store/productId/9NZ3KLHXDJP5?ocid=pdpshare  (or any other distro you like)
   NOTE: this works the best if you set your username in WSL to your username in AD/Gitlab, e.g.  `mustermannm`
1. VScode installation  https://apps.microsoft.com/store/detail/XP9KHM4BK9FZ7Q?ocid=pdpshare
1. Vscode remote extension: https://marketplace.visualstudio.com/items?itemName=ms-vscode-remote.vscode-remote-extensionpack
1. Windows Terminal installation https://www.microsoft.com/store/productId/9N0DX20HK701?ocid=pdpshare
1. Start WSL in windows terminal
1. In WSL: Uniget installation:  https://docs.uniget.dev/installation/
1. Tools we need:
   ```bash
   sudo add-apt-repository ppa:wslutilities/wslu
   sudo apt update
   sudo apt install tree git vim nano python3 wslu
   sudo uniget update
   sudo uniget install jq yq kubectl helm glab docker nerdctl buildx kubeswitch gocryptfs passage jf regclient dive
   ```
1. Generate a Personal Access Token (PAT) for Gitlab: https://gitlab.haufedev.systems/-/user_settings/personal_access_tokens
   - Name: `onboarding`
   - Scopes: `api`, `read_user`, `read_repository`, `write_repository`
   - Expiration: `never`
   - Create token
1. In your WSL, export the token as environment variable:
   ```bash
   export GITLAB_HOST=https://gitlab.haufedev.systems
   export GITLAB_TOKEN=<your token>
   ```
1. Fork this repository to your personal namespace as private repository. e.g. `MustermannM/onboarding`
1. Clone the repository:
   ```bash
   GITLAB_USER=<Your Gitlab Username>
   mkdir -p ~/repos/gitlab.haufedev.systems/${GITLAB_USER}
   git clone https://${GITLAB_USER}:${GITLAB_TOKEN}@gitlab.haufedev.systems/${GITLAB_USER}/onboarding.git ~/repos/gitlab.haufedev.systems/${GITLAB_USER}/onboarding
   ```
1. Change into the directory:
   ```
   cd ~/repos/gitlab.haufedev.systems/${GITLAB_USER}/onboarding
   ```
1. Start the onboarding script:
   ```bash
   source onboarding.sh
   ```



