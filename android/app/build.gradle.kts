plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "com.zeta.shell"
    compileSdk = 35
    buildToolsVersion = "35.0.0"

    defaultConfig {
        applicationId = providers.gradleProperty("appId").orNull
            ?: error("Provide -PappId with a valid application ID")
        minSdk = 26
        targetSdk = 35
        versionCode = 1
        versionName = "1.0"
    }

    dependencies {
        implementation("com.google.crypto.tink:tink-android:1.16.0")
        testImplementation("junit:junit:4.13.2")
        testImplementation("org.json:json:20250107")
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions {
        jvmTarget = "17"
    }
}
