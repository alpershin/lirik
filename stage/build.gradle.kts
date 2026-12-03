plugins {
    id("com.android.library")
    id("org.jetbrains.kotlin.android")
}

group = "io.github.zcag.nowstage"
version = "0.1"

android {
    namespace = "io.github.zcag.nowstage"
    compileSdk = 35

    defaultConfig {
        minSdk = 29
        consumerProguardFiles("consumer-rules.pro")
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

kotlin { compilerOptions.jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17 }

dependencies {
    api("androidx.car.app:app:1.9.0-alpha03")
    implementation("androidx.core:core-ktx:1.15.0")
    implementation("androidx.palette:palette-ktx:1.0.0")
}
