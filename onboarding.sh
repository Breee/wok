#!/bin/bash

echo -e "\033[1;35m🌟 Welcome to the GitLab Onboarding Script! 🌟\033[0m"
echo -e "\033[1;36mThis script will:\033[0m"
echo -e "   1️⃣ Verify the tools needed to interact with GitLab."
echo -e "   2️⃣ Set up your GitLab host and token securely."
echo -e "   3️⃣ Fetch your GitLab user information to configure Git."
echo -e "   4️⃣ Optionally generate and upload an SSH key for secure communication."
echo -e "   5️⃣ Configure Git for global use with your information."
echo -e "   6️⃣ Add helpers for an optimized workflow."
echo -e "   7️⃣ Securely store credentials using Passage for long-term use."
echo ""
echo -e "\033[1;32mLet’s get started! 🚀\033[0m"

# Step 1: Verify required tools
echo -e "\033[1;36m🔍 Step 1: Verifying required tools...\033[0m"

if ! command -v glab &> /dev/null; then
    echo -e "\033[1;31m🚨 glab CLI is not installed.\033[0m"
    echo -e "👉 \033[1;33mInstall it by following the instructions at: https://gitlab.com/gitlab-org/cli\033[0m"
    exit 1
fi

if ! command -v jq &> /dev/null; then
    echo -e "\033[1;31m🚨 jq (JSON parser) is not installed.\033[0m"
    echo -e "👉 \033[1;33mInstall it by running: sudo apt install jq\033[0m"
    exit 1
fi

echo -e "\033[1;32m✅ Required tools are installed and ready to use!\033[0m"
echo ""

# Step 2: Set up GitLab host and token
echo -e "\033[1;36m🔐 Step 2: Setting up GitLab credentials...\033[0m"
echo -e "   Why? These credentials allow the script to securely interact with your GitLab account."

if [ -z "$GITLAB_HOST" ] || [ -z "$GITLAB_TOKEN" ]; then
    echo -e "🔑 \033[1;33mYour GitLab host and token are not set as environment variables.\033[0m"
    echo -n "   👉 Enter your GitLab host (e.g., https://gitlab.com): "
    read -r GITLAB_HOST
    echo -n "   👉 Enter your GitLab token (keep this secret): "
    read -sr GITLAB_TOKEN
    echo ""
fi

export GITLAB_HOST
export GITLAB_TOKEN
echo -e "\033[1;32m✅ GitLab host and token are set securely.\033[0m"
echo ""

# Step 3: Fetch and confirm user information
echo -e "\033[1;36m📋 Step 3: Fetching your GitLab user information...\033[0m"
echo -e "   Why? This information is used to configure your Git settings."

USER_INFO=$(glab api /user)
USERNAME=$(echo "$USER_INFO" | jq -r '.username')
NAME=$(echo "$USER_INFO" | jq -r '.name')
EMAIL=$(echo "$USER_INFO" | jq -r '.email')

echo -e "\033[1;34mHere’s what we found in your GitLab account:\033[0m"
echo "   Username: $USERNAME"
echo "   Name: $NAME"
echo "   Email: $EMAIL"
echo -n "   👉 Is this information correct? (y/n): "
read -r CONFIRMATION

if [ "$CONFIRMATION" != "y" ]; then
    echo -e "\033[1;31m❌ Please update your information in GitLab and run this script again.\033[0m"
    exit 1
fi

echo -e "\033[1;32m✅ User information confirmed.\033[0m"
echo ""

# Step 4: Configure Git globally
echo -e "\033[1;36m🛠️ Step 4: Configuring Git with your user information...\033[0m"
echo -e "   Why? This ensures that commits you make will use your GitLab account details."

git config --global user.name "$NAME"
git config --global user.email "$EMAIL"

echo -e "\033[1;32m✅ Git has been configured globally with your name and email.\033[0m"
echo ""

# Step 5: SSH key setup
echo -e -n "🔑 \033[1;36mStep 5: Would you like to generate and upload an SSH key to GitLab? (y/n): \033[0m"
read -r SSH_CONFIRMATION

if [ "$SSH_CONFIRMATION" == "y" ]; then
    echo -e "\033[1;36m🔒 Generating a new SSH key...\033[0m"
    echo -e "   Why? SSH keys allow secure, password-free interaction with GitLab repositories."
    rm -f /home/${USER}/.ssh/id_ed25519_onboarding
    ssh-keygen -t ed25519 -C "$EMAIL" -f /home/${USER}/.ssh/id_ed25519_onboarding -N ""
    echo -e "\033[1;32m✅ SSH key generated successfully.\033[0m"
    echo -e "   🚀 Uploading the SSH key to your GitLab account..."
    glab api /user/keys -X POST \
        -F "title=Onboarding SSH key" \
        -F "key=$(cat /home/${USER}/.ssh/id_ed25519_onboarding.pub)" \
        -F "usage_type=auth_and_signing"
    echo -e "\033[1;32m✅ SSH key added to GitLab.\033[0m"
    echo ""
fi

# Step 6: Add helpers to shell configuration
echo -e "\033[1;36m🛠️ Step 6: Adding helper scripts to your shell configuration...\033[0m"
echo -e "   Why? These helpers simplify your workflow by automating repetitive tasks."

if grep -q ".helpers.env" /home/${USER}/.bashrc; then
    echo -e "\033[1;33m⚠️ Helpers are already added to .bashrc.\033[0m"
else
    echo "source $(pwd)/.helpers.env" >> /home/${USER}/.bashrc
    echo -e "\033[1;32m✅ Helpers added to .bashrc.\033[0m"
fi
source /home/${USER}/.bashrc
echo ""

# Step 7: Configure Git credentials for long-term use
echo -e "\033[1;36m🔐 Step 7: Configuring Git credentials for long-term use...\033[0m"
echo -e "   Why? This prevents you from having to enter your credentials repeatedly."

if [ -f /home/${USER}/.passage/.git-credentials ]; then
    echo -e "\033[1;33m⚠️ Git credentials file already exists.\033[0m"
else
    GITLAB_HOST_NO_PROTOCOL=$(echo $GITLAB_HOST | sed 's|https://||')
    echo "https://${USERNAME}:${GITLAB_TOKEN}@${GITLAB_HOST_NO_PROTOCOL}" > /home/${USER}/.passage/.git-credentials
    git config --global credential.helper "store --file /home/${USER}/.passage/.git-credentials"
    echo -e "\033[1;32m✅ Git credentials configured for long-term use.\033[0m"
fi
echo ""

# Step 8: Save credentials using Passage
echo -e "\033[1;36m🔒 Step 8: Saving credentials securely with Passage...\033[0m"
echo -e "   Why? This ensures your credentials are encrypted and securely stored."
add_pass "GITLAB_HOST.env" "$GITLAB_HOST"
add_pass "GITLAB_TOKEN.env" "$GITLAB_TOKEN"
echo -e "\033[1;32m✅ GitLab credentials saved securely.\033[0m"

# Final message
echo -e "\033[1;32m🎉 Onboarding completed successfully! You’re now ready to work with GitLab. 🚀\033[0m"
