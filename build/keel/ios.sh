#!/bin/sh
# Build, sign, install and launch OneCatch on a physical iPhone/iPad.
# Keel builds iOS directly without an Xcode app project; the tiny inline
# Signing.xcodeproj below is only created in $tmp to let Xcode auto-fetch a
# development .mobileprovision for the target device.
set -eu
cd "$(dirname "$0")/../.."
: "${IOS_TEAM:?Set IOS_TEAM to your Apple development team ID}"
: "${IOS_DEVICE:?Set IOS_DEVICE to the paired device UDID}"
bundle="$(plutil -extract appid raw keel.json).dev.$IOS_TEAM"
tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT

mkdir "$tmp/Signing.xcodeproj"
cat > "$tmp/Signing.xcodeproj/project.pbxproj" <<'EOF'
// !$*UTF8*$!
{
    archiveVersion = 1;
    objectVersion = 56;
    rootObject = Project;
    objects = {
        Project = {
            isa = PBXProject;
            compatibilityVersion = "Xcode 14.0";
            buildConfigurationList = ProjectConfigs;
            mainGroup = Main;
            targets = (App);
        };
        Main = { isa = PBXGroup; children = (Source, Product); sourceTree = "<group>"; };
        Source = { isa = PBXFileReference; path = main.c; sourceTree = "<group>"; lastKnownFileType = sourcecode.c.c; };
        Product = { isa = PBXFileReference; path = Signing.app; sourceTree = BUILT_PRODUCTS_DIR; explicitFileType = wrapper.application; };
        File = { isa = PBXBuildFile; fileRef = Source; };
        Sources = { isa = PBXSourcesBuildPhase; files = (File); };
        App = {
            isa = PBXNativeTarget;
            name = Signing;
            productName = Signing;
            productType = "com.apple.product-type.application";
            productReference = Product;
            buildConfigurationList = AppConfigs;
            buildPhases = (Sources);
        };
        ProjectConfigs = { isa = XCConfigurationList; buildConfigurations = (ProjectDebug); defaultConfigurationName = Debug; };
        ProjectDebug = { isa = XCBuildConfiguration; name = Debug; buildSettings = {
            SDKROOT = iphoneos;
            IPHONEOS_DEPLOYMENT_TARGET = 18.0;
        }; };
        AppConfigs = { isa = XCConfigurationList; buildConfigurations = (AppDebug); defaultConfigurationName = Debug; };
        AppDebug = { isa = XCBuildConfiguration; name = Debug; buildSettings = {
            PRODUCT_NAME = Signing;
            ALWAYS_SEARCH_USER_PATHS = NO;
            CODE_SIGN_STYLE = Automatic;
            GENERATE_INFOPLIST_FILE = YES;
            INFOPLIST_KEY_UILaunchScreen_Generation = YES;
            INFOPLIST_KEY_UISupportedInterfaceOrientations = "UIInterfaceOrientationPortrait UIInterfaceOrientationPortraitUpsideDown UIInterfaceOrientationLandscapeLeft UIInterfaceOrientationLandscapeRight";
            TARGETED_DEVICE_FAMILY = "1,2";
        }; };
    };
}
EOF
echo 'int main(void) { return 0; }' > "$tmp/main.c"
xcodebuild -quiet -project "$tmp/Signing.xcodeproj" -scheme Signing \
    -destination "platform=iOS,id=$IOS_DEVICE" -derivedDataPath "$tmp/dd" \
    -allowProvisioningUpdates -allowProvisioningDeviceRegistration \
    DEVELOPMENT_TEAM="$IOS_TEAM" PRODUCT_BUNDLE_IDENTIFIER="$bundle" \
    CONFIGURATION_BUILD_DIR="$tmp/signed" build
app="$tmp/signed/Signing.app"
codesign -d --extract-certificates="$tmp/cert" "$app"
identity=$(shasum -a 1 "$tmp/cert0" | cut -d ' ' -f 1)

# Keep the personal development bundle ID out of the tracked keel.json.
root=$PWD
for item in go.mod go.sum cmd internal pkg build; do
    ln -s "$root/$item" "$tmp/$item"
done
plutil -replace appid -string "$bundle" -o "$tmp/keel.json" keel.json
version=$(awk '/^## [0-9]+\.[0-9]+\.[0-9]+/ {print $2; exit}' CHANGELOG.md)
plutil -replace version -string "$version" -o "$tmp/keel.json" "$tmp/keel.json"
cd "$tmp"
GOWORK=off go tool keel build -target ios -device -sign "$identity" \
    -provision "$app/embedded.mobileprovision" -o "$root/dist"
ditto -x -k "$root/dist/ios/onecatch-keel.ipa" "$tmp"
codesign --verify --strict Payload/onecatch-keel.app
xcrun devicectl device install app --device "$IOS_DEVICE" Payload/onecatch-keel.app
xcrun devicectl device process launch --device "$IOS_DEVICE" "$bundle"
