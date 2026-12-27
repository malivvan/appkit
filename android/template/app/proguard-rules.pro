# Add project specific ProGuard rules here.
# You can control the set of applied configuration files using the
# proguardFiles setting in build.gradle.

# Keep native methods
-keepclasseswithmembernames class * {
    native <methods>;
}

# Keep Appkit bridge classes
-keep class com.malivvan.appkit.AppkitBridge { *; }
-keep class com.malivvan.appkit.AppkitJSBridge { *; }
