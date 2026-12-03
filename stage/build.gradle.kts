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

    testOptions.unitTests.isIncludeAndroidResources = true
    testOptions.unitTests.all { t ->
        if (project.hasProperty("nowstage.previews")) { t.systemProperty("nowstage.previews", "1"); t.outputs.upToDateWhen { false } }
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
    testImplementation("junit:junit:4.13.2")
    testImplementation("org.robolectric:robolectric:4.16")
}
