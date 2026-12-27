# Add project specific ProGuard rules here.
# You can control the set of applied configuration files using the
# proguardFiles setting in build.gradle.

# Keep native methods
-keepclasseswithmembernames class * {
    native <methods>;
}

# Keep Appkit bridge classes (also reachable from JavaScript)
-keep class com.malivvan.appkit.AppkitBridge { *; }
-keep class com.malivvan.appkit.AppkitJSBridge { *; }

# Preserve @JavascriptInterface methods and the annotations R8 may drop.
-keepclassmembers class * {
    @android.webkit.JavascriptInterface <methods>;
}
-keepattributes Signature,InnerClasses,EnclosingMethod,*Annotation*

# androidx.security:security-crypto (Tink) references optional compile-time
# annotations that are not packaged on Android; silence R8 so release builds
# with minification enabled succeed.
-dontwarn javax.annotation.Nullable
-dontwarn javax.annotation.concurrent.GuardedBy

