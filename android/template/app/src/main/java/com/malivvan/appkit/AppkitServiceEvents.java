package com.malivvan.appkit;

/**
 * Shared event bridge for bound services and broadcast receivers (VPN,
 * notification listener, device admin, call screening). These components may be
 * instantiated before {@link AppkitBridge} (and therefore before the Go library
 * is loaded by the Activity), so this helper loads the native library itself and
 * forwards every event to Go / the page via a single JNI export.
 */
public final class AppkitServiceEvents {
    static {
        try {
            System.loadLibrary("appkit");
        } catch (Throwable ignored) {
        }
    }

    private AppkitServiceEvents() {
    }

    private static native void nativeServiceEvent(String name, String json);

    /** Forward a typed event to Go (and the page) from any bound service/receiver. */
    public static void emit(String name, String json) {
        try {
            nativeServiceEvent(name, json);
        } catch (Throwable ignored) {
        }
    }
}
