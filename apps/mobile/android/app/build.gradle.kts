import java.util.Properties

// A self-built app with push supplies app/google-services.json from its own
// Firebase project (docs/mobile.md, "Push"); it is never in the repository.
// Only then the Google services plugin reads it and Firebase Messaging is
// compiled in (packages/telecom); default builds stay free of it.
buildscript {
    if (file("google-services.json").exists()) {
        repositories {
            google()
            mavenCentral()
        }
        dependencies {
            classpath("com.google.gms:google-services:4.4.3")
        }
    }
}

plugins {
    id("com.android.application")
    // The Flutter Gradle Plugin must be applied after the Android and Kotlin Gradle plugins.
    id("dev.flutter.flutter-gradle-plugin")
}

// Release signing comes from android/key.properties, which is never in the
// repository (docs/mobile.md, "Accounts and keys"). Without it a release
// build is unsigned and everything else still builds.
if (file("google-services.json").exists()) {
    apply(plugin = "com.google.gms.google-services")
}

val keyProperties = Properties().apply {
    val file = rootProject.file("key.properties")
    if (file.exists()) file.inputStream().use { load(it) }
}

android {
    namespace = "org.neopbx.app"
    compileSdk = flutter.compileSdkVersion
    ndkVersion = flutter.ndkVersion

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }

    defaultConfig {
        applicationId = "org.neopbx.app"
        // Android 9: a self-managed ConnectionService (8.0 and later) and
        // passkeys through the Credential Manager (9 and later).
        minSdk = 28
        targetSdk = flutter.targetSdkVersion
        versionCode = flutter.versionCode
        versionName = flutter.versionName
    }

    signingConfigs {
        if (keyProperties.containsKey("storeFile")) {
            create("release") {
                storeFile = file(keyProperties.getProperty("storeFile"))
                storePassword = keyProperties.getProperty("storePassword")
                keyAlias = keyProperties.getProperty("keyAlias")
                keyPassword = keyProperties.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        release {
            signingConfig = signingConfigs.findByName("release")
        }
    }
}

kotlin {
    compilerOptions {
        jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17
    }
}

flutter {
    source = "../.."
}

// Compile the Google Play Services Credential Manager adapter (needed only for
// passkeys on Android 9 to 13; Android 14 and later use the platform framework
// through androidx.credentials:credentials alone) only when google-services.json
// is supplied or -PneopbxEnablePlayServices=true is set, keeping default builds
// free of proprietary Play Services libraries.
val enablePlayServices: Boolean = run {
    val explicit = (project.findProperty("neopbxEnablePlayServices") as? String)?.toBoolean() ?: false
    val appFile = project.file("google-services.json").exists()
    val rootFile = rootProject.file("google-services.json").exists()
    explicit || appFile || rootFile
}

dependencies {
    implementation("androidx.browser:browser:1.9.0")
    implementation("androidx.camera:camera-camera2:1.4.2")
    implementation("androidx.camera:camera-core:1.4.2")
    implementation("androidx.camera:camera-lifecycle:1.4.2")
    implementation("androidx.camera:camera-view:1.4.2")
    implementation("androidx.credentials:credentials:1.5.0")
    if (enablePlayServices) {
        implementation("androidx.credentials:credentials-play-services-auth:1.5.0")
    }
    implementation("com.google.zxing:core:3.5.3")
    testImplementation("junit:junit:4.13.2")
}
