package com.malivvan.appkit;

import android.net.Uri;
import android.util.Log;
import android.webkit.WebResourceResponse;

import androidx.annotation.NonNull;
import androidx.annotation.Nullable;
import androidx.webkit.WebViewAssetLoader;

import java.io.ByteArrayInputStream;
import java.io.InputStream;
import java.util.Collections;
import java.util.HashMap;
import java.util.Map;

/**
 * AppkitPathHandler implements WebViewAssetLoader.PathHandler to serve assets
 * from the Go asset server. This allows the WebView to load assets without
 * using a network server, similar to iOS's WKURLSchemeHandler.
 */
public class AppkitPathHandler implements WebViewAssetLoader.PathHandler {
    private static final String TAG = "AppkitPathHandler";
    private static final boolean DEBUG = BuildConfig.DEBUG;
    private static final Map<String, String> BASE_HEADERS = createBaseHeaders();

    private static Map<String, String> createBaseHeaders() {
        Map<String, String> headers = new HashMap<>();
        headers.put("Access-Control-Allow-Origin", "*");
        headers.put("Cache-Control", "no-cache");
        headers.put("Cross-Origin-Opener-Policy", "same-origin");
        headers.put("Cross-Origin-Embedder-Policy", "require-corp");
        headers.put("Cross-Origin-Resource-Policy", "same-origin");
        return Collections.unmodifiableMap(headers);
    }

    private final AppkitBridge bridge;

    public AppkitPathHandler(AppkitBridge bridge) {
        this.bridge = bridge;
    }

    @Nullable
    @Override
    public WebResourceResponse handle(@NonNull String path) {
        if (DEBUG) Log.d(TAG, "Handling path: " + path);

        // Normalize path
        if (path.isEmpty() || path.equals("/")) {
            path = "/index.html";
        }

        // Get asset from Go
        byte[] data = bridge.serveAsset(path, "GET", "{}");

        if (data == null || data.length == 0) {
            Log.w(TAG, "Asset not found: " + path);
            return null; // Return null to let WebView handle 404
        }

        // Determine MIME type
        String mimeType = bridge.getAssetMimeType(path);
        if (DEBUG) Log.d(TAG, "Serving " + path + " with type " + mimeType + " (" + data.length + " bytes)");

        // Create response. Keep the same cross-origin isolation headers as the
        // desktop backends so SharedArrayBuffer / crossOriginIsolated work in the
        // Android WebView too.
        InputStream inputStream = new ByteArrayInputStream(data);
        String csp = bridge.getCSP();
        Map<String, String> headers = BASE_HEADERS;
        if (csp != null && !csp.isEmpty()) {
            headers = new HashMap<>(BASE_HEADERS);
            headers.put("Content-Security-Policy", csp);
        }

        return new WebResourceResponse(
                mimeType,
                "UTF-8",
                200,
                "OK",
                headers,
                inputStream
        );
    }
}
