package com.openmodu.onecatch.mobile;

import android.app.Activity;
import android.app.Fragment;
import android.app.FragmentManager;
import android.content.ClipData;
import android.content.ClipboardManager;
import android.content.ContentResolver;
import android.content.Context;
import android.content.ContextWrapper;
import android.content.Intent;
import android.database.Cursor;
import android.graphics.Bitmap;
import android.graphics.BitmapFactory;
import android.graphics.Matrix;
import android.media.ExifInterface;
import android.net.Uri;
import android.os.Build;
import android.provider.MediaStore;
import android.provider.OpenableColumns;
import android.view.View;

import java.io.ByteArrayOutputStream;
import java.io.InputStream;
import java.util.ArrayList;
import java.util.List;

/**
 * Headless Fragment that launches Android's native Photo Picker (API 33+)
 * or ACTION_GET_CONTENT image picker without requiring storage permissions,
 * streams selected images on a background thread, and forwards bytes to Go.
 */
public final class PhotoPickerFragment extends Fragment {
	private static final String TAG = "onecatch_photo_picker";
	private static final int REQ_PICK = 0x4F43;
	private static final int MAX_BYTES = 10 * 1024 * 1024;
	private static final int RECOMPRESS_THRESHOLD = 4 * 1024 * 1024;
	private static final int MAX_DIMENSION = 2048;

	private long pendingCallbackId;
	private int pendingMaxCount = 4;

	private static native void nativeOnImagePicked(long callbackId, String name, String mimeType, byte[] data);
	private static native void nativeOnPickDone(long callbackId, String errMsg);
	private static native void nativeOnClipboardRead(long callbackId, String text, String errMsg);

	public static void readClipboard(final View view, final long callbackId) {
		if (view == null) {
			nativeOnClipboardRead(callbackId, "", "view_unavailable");
			return;
		}
		view.post(new Runnable() {
			@Override
			public void run() {
				try {
					Context ctx = view.getContext();
					ClipboardManager cm = (ClipboardManager) ctx.getSystemService(Context.CLIPBOARD_SERVICE);
					if (cm == null) {
						nativeOnClipboardRead(callbackId, "", "clipboard_unavailable");
						return;
					}
					ClipData clip = cm.getPrimaryClip();
					if (clip == null || clip.getItemCount() < 1) {
						nativeOnClipboardRead(callbackId, "", "");
						return;
					}
					CharSequence cs = clip.getItemAt(0).coerceToText(ctx);
					nativeOnClipboardRead(callbackId, cs != null ? cs.toString() : "", "");
				} catch (Throwable t) {
					nativeOnClipboardRead(callbackId, "", t.getMessage() != null ? t.getMessage() : "clipboard_read_failed");
				}
			}
		});
	}

	public static void pick(final View view, final long callbackId, final int maxCount) {
		if (view == null) {
			nativeOnPickDone(callbackId, "view_unavailable");
			return;
		}
		final int limit = maxCount <= 0 ? 1 : maxCount;
		view.post(new Runnable() {
			@Override
			public void run() {
				Activity activity = findActivity(view.getContext());
				if (activity == null || activity.isFinishing()) {
					nativeOnPickDone(callbackId, "activity_unavailable");
					return;
				}
				try {
					FragmentManager fm = activity.getFragmentManager();
					PhotoPickerFragment frag = (PhotoPickerFragment) fm.findFragmentByTag(TAG);
					if (frag == null) {
						frag = new PhotoPickerFragment();
						fm.beginTransaction().add(frag, TAG).commitAllowingStateLoss();
						fm.executePendingTransactions();
					}
					frag.launch(callbackId, limit);
				} catch (Throwable t) {
					nativeOnPickDone(callbackId, t.getMessage() != null ? t.getMessage() : "picker_launch_failed");
				}
			}
		});
	}

	private static Activity findActivity(Context ctx) {
		while (ctx instanceof ContextWrapper) {
			if (ctx instanceof Activity) {
				return (Activity) ctx;
			}
			ctx = ((ContextWrapper) ctx).getBaseContext();
		}
		return null;
	}

	private void launch(long callbackId, int maxCount) {
		this.pendingCallbackId = callbackId;
		this.pendingMaxCount = maxCount;
		Activity activity = getActivity();
		if (activity == null) {
			nativeOnPickDone(callbackId, "activity_unavailable");
			return;
		}
		Intent intent = null;
		if (Build.VERSION.SDK_INT >= 33) {
			Intent modern = new Intent("android.provider.action.PICK_IMAGES");
			modern.setType("image/*");
			if (maxCount > 1) {
				int sysMax = maxCount;
				try {
					int platformMax = MediaStore.getPickImagesMaxLimit();
					if (platformMax > 1 && sysMax > platformMax) {
						sysMax = platformMax;
					}
				} catch (Throwable ignored) {
				}
				modern.putExtra("android.provider.extra.PICK_IMAGES_MAX", sysMax);
			}
			if (modern.resolveActivity(activity.getPackageManager()) != null) {
				intent = modern;
			}
		}
		if (intent == null) {
			intent = new Intent(Intent.ACTION_GET_CONTENT);
			intent.setType("image/*");
			intent.addCategory(Intent.CATEGORY_OPENABLE);
			if (maxCount > 1) {
				intent.putExtra(Intent.EXTRA_ALLOW_MULTIPLE, true);
			}
		}
		try {
			startActivityForResult(intent, REQ_PICK);
		} catch (Throwable t) {
			this.pendingCallbackId = 0;
			nativeOnPickDone(callbackId, t.getMessage() != null ? t.getMessage() : "picker_open_failed");
		}
	}

	@Override
	public void onActivityResult(int requestCode, int resultCode, Intent data) {
		super.onActivityResult(requestCode, resultCode, data);
		if (requestCode != REQ_PICK) {
			return;
		}
		final long callbackId = this.pendingCallbackId;
		final int limit = this.pendingMaxCount;
		this.pendingCallbackId = 0;
		if (callbackId == 0) {
			return;
		}
		if (resultCode != Activity.RESULT_OK || data == null) {
			nativeOnPickDone(callbackId, "");
			return;
		}
		final List<Uri> uris = new ArrayList<Uri>();
		ClipData clip = data.getClipData();
		if (clip != null && clip.getItemCount() > 0) {
			for (int i = 0; i < clip.getItemCount() && uris.size() < limit; i++) {
				Uri u = clip.getItemAt(i).getUri();
				if (u != null) {
					uris.add(u);
				}
			}
		} else if (data.getData() != null) {
			uris.add(data.getData());
		}
		if (uris.isEmpty()) {
			nativeOnPickDone(callbackId, "");
			return;
		}
		final Context appCtx = getActivity() != null ? getActivity().getApplicationContext() : null;
		if (appCtx == null) {
			nativeOnPickDone(callbackId, "context_unavailable");
			return;
		}
		new Thread(new Runnable() {
			@Override
			public void run() {
				String lastErr = "";
				int sent = 0;
				ContentResolver cr = appCtx.getContentResolver();
				for (int i = 0; i < uris.size(); i++) {
					Uri uri = uris.get(i);
					try {
						String name = queryDisplayName(cr, uri, "image-" + (i + 1) + ".jpg");
						String mime = cr.getType(uri);
						if (mime == null) {
							mime = "";
						}
						byte[] raw = readBytes(cr, uri, MAX_BYTES + 1);
						if (raw == null || raw.length == 0) {
							continue;
						}
						boolean needsConvert = raw.length > RECOMPRESS_THRESHOLD || !isStandardMime(mime);
						if (needsConvert) {
							byte[] converted = transcodeToJpeg(cr, uri);
							if (converted != null && converted.length > 0 && converted.length <= MAX_BYTES) {
								raw = converted;
								mime = "image/jpeg";
								name = replaceExt(name, ".jpg");
							}
						}
						if (raw.length > MAX_BYTES) {
							lastErr = "图片过大，超过 10MB 限制";
							continue;
						}
						nativeOnImagePicked(callbackId, name, mime, raw);
						sent++;
					} catch (Throwable t) {
						if (lastErr.isEmpty()) {
							lastErr = "读取所选图片失败";
						}
					}
				}
				nativeOnPickDone(callbackId, sent > 0 ? "" : lastErr);
			}
		}, "onecatch-photo-read").start();
	}

	private static boolean isStandardMime(String mime) {
		if (mime == null) {
			return false;
		}
		String m = mime.toLowerCase();
		return m.equals("image/png") || m.equals("image/jpeg") || m.equals("image/webp") || m.equals("image/gif");
	}

	private static String replaceExt(String name, String newExt) {
		int dot = name.lastIndexOf('.');
		if (dot > 0) {
			return name.substring(0, dot) + newExt;
		}
		return name + newExt;
	}

	private static String queryDisplayName(ContentResolver cr, Uri uri, String fallback) {
		Cursor cursor = null;
		try {
			cursor = cr.query(uri, new String[]{OpenableColumns.DISPLAY_NAME}, null, null, null);
			if (cursor != null && cursor.moveToFirst()) {
				int idx = cursor.getColumnIndex(OpenableColumns.DISPLAY_NAME);
				if (idx >= 0) {
					String name = cursor.getString(idx);
					if (name != null && name.trim().length() > 0) {
						return name.trim();
					}
				}
			}
		} catch (Throwable ignored) {
		} finally {
			if (cursor != null) {
				cursor.close();
			}
		}
		return fallback;
	}

	private static byte[] readBytes(ContentResolver cr, Uri uri, int maxLen) throws Exception {
		InputStream in = cr.openInputStream(uri);
		if (in == null) {
			return null;
		}
		try {
			ByteArrayOutputStream out = new ByteArrayOutputStream(64 * 1024);
			byte[] buf = new byte[32 * 1024];
			int total = 0;
			int n;
			while ((n = in.read(buf)) > 0) {
				total += n;
				if (total > maxLen) {
					// Return oversized marker so caller triggers transcodeToJpeg.
					out.write(buf, 0, Math.min(n, 1));
					return new byte[maxLen];
				}
				out.write(buf, 0, n);
			}
			return out.toByteArray();
		} finally {
			in.close();
		}
	}

	private static byte[] transcodeToJpeg(ContentResolver cr, Uri uri) {
		try {
			BitmapFactory.Options bounds = new BitmapFactory.Options();
			bounds.inJustDecodeBounds = true;
			InputStream s1 = cr.openInputStream(uri);
			if (s1 == null) {
				return null;
			}
			try {
				BitmapFactory.decodeStream(s1, null, bounds);
			} finally {
				s1.close();
			}
			if (bounds.outWidth <= 0 || bounds.outHeight <= 0) {
				return null;
			}
			int sample = 1;
			while ((bounds.outWidth / sample) > MAX_DIMENSION * 2 || (bounds.outHeight / sample) > MAX_DIMENSION * 2) {
				sample *= 2;
			}
			BitmapFactory.Options opts = new BitmapFactory.Options();
			opts.inSampleSize = sample;
			InputStream s2 = cr.openInputStream(uri);
			if (s2 == null) {
				return null;
			}
			Bitmap bmp;
			try {
				bmp = BitmapFactory.decodeStream(s2, null, opts);
			} finally {
				s2.close();
			}
			if (bmp == null) {
				return null;
			}
			try {
				int rotation = readExifRotation(cr, uri);
				int w = bmp.getWidth();
				int h = bmp.getHeight();
				int maxSide = Math.max(w, h);
				Bitmap scaled = bmp;
				if (maxSide > MAX_DIMENSION || rotation != 0) {
					Matrix m = new Matrix();
					if (maxSide > MAX_DIMENSION) {
						float scale = (float) MAX_DIMENSION / (float) maxSide;
						m.postScale(scale, scale);
					}
					if (rotation != 0) {
						m.postRotate(rotation);
					}
					scaled = Bitmap.createBitmap(bmp, 0, 0, w, h, m, true);
				}
				try {
					ByteArrayOutputStream out = new ByteArrayOutputStream(128 * 1024);
					scaled.compress(Bitmap.CompressFormat.JPEG, 88, out);
					return out.toByteArray();
				} finally {
					if (scaled != bmp) {
						scaled.recycle();
					}
				}
			} finally {
				bmp.recycle();
			}
		} catch (Throwable ignored) {
			return null;
		}
	}

	private static int readExifRotation(ContentResolver cr, Uri uri) {
		if (Build.VERSION.SDK_INT < 24) {
			return 0;
		}
		InputStream in = null;
		try {
			in = cr.openInputStream(uri);
			if (in == null) {
				return 0;
			}
			ExifInterface exif = new ExifInterface(in);
			int ori = exif.getAttributeInt(ExifInterface.TAG_ORIENTATION, ExifInterface.ORIENTATION_NORMAL);
			if (ori == ExifInterface.ORIENTATION_ROTATE_90) return 90;
			if (ori == ExifInterface.ORIENTATION_ROTATE_180) return 180;
			if (ori == ExifInterface.ORIENTATION_ROTATE_270) return 270;
		} catch (Throwable ignored) {
		} finally {
			if (in != null) {
				try { in.close(); } catch (Throwable ignored) {}
			}
		}
		return 0;
	}
}
