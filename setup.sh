#!/bin/bash

set -e

sudo apt update 
sudo apt upgrade
sudo apt install -y python3 python3-venv python3-pip

python3 -m venv venv
source venv/bin/activate
python3 -m pip install ansible

ansible-playbook playbook.yaml
