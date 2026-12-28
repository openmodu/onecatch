#!/bin/sh
# Xcode provisions a temporary target. Only the Keel app is installed.
set -eu
cd "$(dirname "$0")/../.."
: "${IOS_TEAM:?Set IOS_TEAM to your Apple development team ID}"
: "${IOS_DEVICE:?Set IOS_DEVICE to the paired device UDID}"
bundle="$(plutil -extract appid raw keel.json).dev.$IOS_TEAM"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT
mkdir "$tmp/Signing.xcodeproj"
cp build/keel/ios.pbxproj "$tmp/Signing.xcodeproj/project.pbxproj"
echo 'int main(void) { return 0; }' > "$tmp/main.c"
xcodebuild -quiet -project "$tmp/Signing.xcodeproj" -scheme Signing \
    -destination "platform=iOS,id=$IOS_DEVICE" -derivedDataPath "$tmp/dd" \
    -allowProvisioningUpdates -allowProvisioningDeviceRegistration \
    DEVELOPMENT_TEAM="$IOS_TEAM" PRODUCT_BUNDLE_IDENTIFIER="$bundle" \
    CONFIGURATION_BUILD_DIR="$tmp/signed" build
app="$tmp/signed/Signing.app"
codesign -d --extract-certificates="$tmp/cert" "$app"
identity=$(shasum -a 1 "$tmp/cert0" | cut -d ' ' -f 1)

# Keep the personal development ID out of the shared release configuration.
root=$PWD
cp go.mod go.sum "$tmp/"
sh build/keel/ios-input.sh "$tmp/keel"
(cd "$tmp" && GOWORK=off go mod edit -replace="github.com/dyike/keel=$tmp/keel")
for item in cmd internal pkg build; do
    ln -s "$root/$item" "$tmp/$item"
done
plutil -replace appid -string "$bundle" -o "$tmp/keel.json" keel.json
version=$(awk '/^## [0-9]+\.[0-9]+\.[0-9]+/ {print $2; exit}' CHANGELOG.md)
plutil -replace version -string "$version" "$tmp/keel.json"
cd "$tmp"
GOWORK=off go tool keel build -target ios -device -sign "$identity" \
    -provision "$app/embedded.mobileprovision" -o "$root/dist"
ditto -x -k "$root/dist/ios/onecatch-keel.ipa" "$tmp"
codesign --verify --strict Payload/onecatch-keel.app
xcrun devicectl device install app --device "$IOS_DEVICE" Payload/onecatch-keel.app
xcrun devicectl device process launch --device "$IOS_DEVICE" "$bundle"
