# Adds Xcode, one simulated iPhone and AXe to a macOS image. It runs in the
# machine, which was started with the Mac's own copies as read-only folders:
#   --dir="xcode:/Applications/Xcode.app:ro"
#   --dir="ios:/System/Library/AssetsV2/com_apple_MobileAsset_iOSSimulatorRuntime/<id>.asset:ro"
# and has AXe's release at /tmp/axe.tgz.
set -eo pipefail
shared="/Volumes/My Shared Files"
sudo mkdir -p /Applications/Xcode.app /usr/local/lib/axe
# tar, because ditto and cp fail at symbolic links in a shared folder.
(cd "$shared/xcode" && tar cf - .) | sudo tar -x -p --hfsCompression -f - -C /Applications/Xcode.app
sudo codesign --verify --strict /Applications/Xcode.app
sudo xcode-select -s /Applications/Xcode.app
sudo xcodebuild -license accept
sudo xcodebuild -runFirstLaunch
xcrun simctl runtime add "$shared"/ios/AssetData/Restore/*.dmg
# Without this cache each program of the simulator loads all libraries itself,
# and a machine with 8 GB does nothing but swap.
xcrun simctl runtime dyld_shared_cache update --all
sudo tar xzf /tmp/axe.tgz -C /usr/local/lib/axe
sudo ln -sf /usr/local/lib/axe/axe /usr/local/bin/axe
# The first start of an iPhone is slow, so it happens here.
phone=$(xcrun simctl create phone "iPhone 17")
xcrun simctl bootstatus "$phone" -b
xcrun simctl shutdown "$phone"
