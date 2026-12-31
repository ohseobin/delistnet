plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

android {
    namespace = "com.delistapp.delistnet"
    compileSdk = 35
    defaultConfig {
        applicationId = "com.delistapp.delistnet2"
        minSdk = 29
        targetSdk = 35
        versionCode = 5
        versionName = "2.4"
    }
    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
    kotlinOptions { jvmTarget = "17" }
}

dependencies { implementation(files("libs/core.aar")) }
