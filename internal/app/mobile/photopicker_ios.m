//go:build ios

#import <TargetConditionals.h>
#if TARGET_OS_IPHONE

#import <UIKit/UIKit.h>
#import <PhotosUI/PhotosUI.h>
#import <UniformTypeIdentifiers/UniformTypeIdentifiers.h>
#import <stdlib.h>

extern void onecatchIOSOnImagePicked(long long callbackID, char *name, char *mime, void *data, int length);
extern void onecatchIOSOnPickDone(long long callbackID, char *errMsg);

static UIViewController *onecatchTopViewController(void) {
	UIWindow *keyWindow = nil;
	for (UIScene *scene in UIApplication.sharedApplication.connectedScenes) {
		if (![scene isKindOfClass:[UIWindowScene class]]) {
			continue;
		}
		UIWindowScene *ws = (UIWindowScene *)scene;
		for (UIWindow *w in ws.windows) {
			if (w.isKeyWindow) {
				keyWindow = w;
				break;
			}
		}
		if (keyWindow != nil) {
			break;
		}
		if (keyWindow == nil && ws.windows.count > 0) {
			keyWindow = ws.windows.firstObject;
		}
	}
	UIViewController *top = keyWindow.rootViewController;
	while (top.presentedViewController != nil && !top.presentedViewController.isBeingDismissed) {
		top = top.presentedViewController;
	}
	return top;
}

@interface OneCatchIOSPhotoDelegate : NSObject <PHPickerViewControllerDelegate, UIAdaptivePresentationControllerDelegate>
@property (nonatomic, assign) long long callbackID;
@property (nonatomic, assign) BOOL finished;
@end

static NSMutableDictionary<NSNumber *, OneCatchIOSPhotoDelegate *> *gDelegates = nil;

@implementation OneCatchIOSPhotoDelegate

- (void)finishWithError:(NSString *)errMsg {
	if (self.finished) {
		return;
	}
	self.finished = YES;
	long long cid = self.callbackID;
	if (gDelegates != nil) {
		[gDelegates removeObjectForKey:@(cid)];
	}
	const char *cErr = errMsg ? errMsg.UTF8String : "";
	onecatchIOSOnPickDone(cid, (char *)cErr);
}

- (void)presentationControllerDidDismiss:(UIPresentationController *)presentationController {
	[self finishWithError:@""];
}

- (void)picker:(PHPickerViewController *)picker didFinishPicking:(NSArray<PHPickerResult *> *)results {
	[picker dismissViewControllerAnimated:YES completion:nil];
	if (results.count == 0) {
		[self finishWithError:@""];
		return;
	}

	dispatch_group_t group = dispatch_group_create();
	__block NSString *firstErr = nil;
	__block NSInteger delivered = 0;

	for (NSUInteger i = 0; i < results.count; i++) {
		PHPickerResult *result = results[i];
		NSItemProvider *provider = result.itemProvider;
		if (![provider canLoadObjectOfClass:[UIImage class]]) {
			continue;
		}
		NSString *suggested = provider.suggestedName ?: [NSString stringWithFormat:@"photo_%lu", (unsigned long)(i + 1)];
		dispatch_group_enter(group);
		[provider loadObjectOfClass:[UIImage class] completionHandler:^(__kindof id<NSItemProviderReading> _Nullable object, NSError * _Nullable error) {
			@autoreleasepool {
				UIImage *img = [object isKindOfClass:[UIImage class]] ? (UIImage *)object : nil;
				if (img == nil || error != nil) {
					if (firstErr == nil) {
						firstErr = @"读取所选图片失败";
					}
					dispatch_group_leave(group);
					return;
				}
				NSData *encoded = UIImageJPEGRepresentation(img, 0.88);
				NSString *mime = @"image/jpeg";
				NSString *ext = @"jpg";
				if (encoded == nil || encoded.length == 0) {
					encoded = UIImagePNGRepresentation(img);
					mime = @"image/png";
					ext = @"png";
				}
				if (encoded != nil && encoded.length > 0) {
					NSString *filename = [suggested.pathExtension.length > 0 ? suggested.stringByDeletingPathExtension : suggested stringByAppendingPathExtension:ext];
					onecatchIOSOnImagePicked(self.callbackID, (char *)filename.UTF8String, (char *)mime.UTF8String, (void *)encoded.bytes, (int)encoded.length);
					delivered++;
				} else if (firstErr == nil) {
					firstErr = @"读取所选图片失败";
				}
				dispatch_group_leave(group);
			}
		}];
	}

	dispatch_group_notify(group, dispatch_get_main_queue(), ^{
		[self finishWithError:(delivered > 0 ? @"" : (firstErr ?: @""))];
	});
}

@end

void onecatchIOSPickImages(long long callbackID, int maxCount) {
	dispatch_async(dispatch_get_main_queue(), ^{
		UIViewController *presenter = onecatchTopViewController();
		if (presenter == nil) {
			onecatchIOSOnPickDone(callbackID, (char *)"无法打开系统相册，请稍后重试");
			return;
		}
		if (gDelegates == nil) {
			gDelegates = [NSMutableDictionary dictionary];
		}
		PHPickerConfiguration *config = [[PHPickerConfiguration alloc] init];
		config.filter = [PHPickerFilter imagesFilter];
		config.selectionLimit = maxCount > 0 ? maxCount : 1;
		config.preferredAssetRepresentationMode = PHPickerConfigurationAssetRepresentationModeCompatible;

		PHPickerViewController *picker = [[PHPickerViewController alloc] initWithConfiguration:config];
		OneCatchIOSPhotoDelegate *delegate = [[OneCatchIOSPhotoDelegate alloc] init];
		delegate.callbackID = callbackID;
		gDelegates[@(callbackID)] = delegate;
		picker.delegate = delegate;
		picker.presentationController.delegate = delegate;
		[presenter presentViewController:picker animated:YES completion:nil];
	});
}

#endif
