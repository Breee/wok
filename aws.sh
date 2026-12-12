
function generate_aws_config {
  AWS_SSO_START_URL="https://corewire.awsapps.com/start/#"
  AWS_SSO_REGION="us-east-1"
  AWS_SSO_ROLE_NAME="AdministratorAccess"
  GENERATED_CONFIG_PATH=~/.aws/generated-aws-config
  STRIP_ACCOUNT_NAME_PREFIX=""
  touch $GENERATED_CONFIG_PATH

  echo "[sso-session login]" > $GENERATED_CONFIG_PATH
  echo "sso_start_url = $AWS_SSO_START_URL" >> $GENERATED_CONFIG_PATH
  echo "sso_region = $AWS_SSO_REGION" >> $GENERATED_CONFIG_PATH
  echo "sso_registration_scopes = sso:account:access" >> $GENERATED_CONFIG_PATH
  echo "" >> $GENERATED_CONFIG_PATH

  export AWS_CONFIG_FILE=$GENERATED_CONFIG_PATH
  aws sso login --sso-session "login"

  FILENAME=$(ls -t ~/.aws/sso/cache/ | head -n1)
  AWS_SSO_TOKEN=$(cat ~/.aws/sso/cache/$FILENAME | jq -r .accessToken)
  ACCOUNTS=$(aws sso list-accounts --access-token $AWS_SSO_TOKEN --region ${AWS_SSO_REGION} --output json --no-cli-pager)

  for account in $(echo $ACCOUNTS | jq -r '.accountList[] | @base64'); do
      _jq() {
       echo ${account} | base64 --decode | jq -r ${1}
      }
      account_id=$(_jq '.accountId')
      account_name=$(_jq '.accountName')
      lowercase_account_name=$(echo $account_name | tr '[:upper:]' '[:lower:]')
      trimmed_account_name="${lowercase_account_name#$STRIP_ACCOUNT_NAME_PREFIX}"
      echo "[profile $trimmed_account_name]" >> $GENERATED_CONFIG_PATH
      echo "sso_session = login" >> $GENERATED_CONFIG_PATH
      echo "sso_account_id = $account_id" >> $GENERATED_CONFIG_PATH
      echo "sso_role_name = ${AWS_SSO_ROLE_NAME}" >> $GENERATED_CONFIG_PATH
      echo "region = eu-central-1" >> $GENERATED_CONFIG_PATH
      echo "output = table" >> $GENERATED_CONFIG_PATH
      echo "" >> $GENERATED_CONFIG_PATH
  done
  echo "Generated config file at $GENERATED_CONFIG_PATH:"
  echo "------------------------------------------------"
  cat $GENERATED_CONFIG_PATH
  echo "------------------------------------------------"
  read -p "Are you happy with the generated config? (yes/no): " answer
  if [ "$answer" = "yes" ]; then
    read -p "Do you want to copy the $GENERATED_CONFIG_PATH to ~/.aws/config? (yes / no): " answer
    if [ "$answer" = "yes" ]; then
      echo "Copying $GENERATED_CONFIG_PATH to ~/.aws/config"
      cp $GENERATED_CONFIG_PATH ~/.aws/config
      export AWS_CONFIG_FILE=~/.aws/config
      echo "Done, you can now use the profiles in ~/.aws/config:"
      aws configure list-profiles
    else
      echo "Aborting, you can find the config file here $GENERATED_CONFIG_PATH"
    fi
  else
    echo "Aborting"
  fi
}