# Prepares a macOS machine as an image for sandboxes. It runs in the machine.
set -e
# The sandbox's folder. macOS makes it at the next start.
mkdir -p ~/work
# The agent's home is the user's, where simulators and Xcode's settings are.
ln -sfn ~ ~/work/.home
printf 'work\tUsers/%s/work\n' "$USER" | sudo tee /etc/synthetic.conf >/dev/null
# Where Linux has it, so a session is the same on both.
sudo mkdir -p /etc/ssl/certs /usr/local/bin
sudo ln -sf /etc/ssl/cert.pem /etc/ssl/certs/ca-certificates.crt
for program in "$(brew --prefix node@24)"/bin/{node,npm,npx}; do sudo ln -sf "$program" /usr/local/bin/; done
sudo install -m 755 /tmp/claude /usr/local/bin/claude
rm /tmp/claude
claude --version && node --version && git --version && sw_vers -productVersion
# An agent clicks in Mac apps through System Events. Otherwise macOS asks for
# permission in a window, and nobody is there to answer. Tart's guest agent, which
# starts the agent's commands, gets what the image gives to osascript.
privacy="$HOME/Library/Application Support/com.apple.TCC/TCC.db"
guest=$(sqlite3 "$privacy" "select client from access where service='kTCCServiceAccessibility' and client like '%/tart-guest-agent'")
sqlite3 "$privacy" "create temp table t as select * from access where service='kTCCServiceAppleEvents' and client='/usr/bin/osascript' and indirect_object_identifier='com.apple.systemevents';
update t set client='$guest', csreq=null; insert or replace into access select * from t;"
