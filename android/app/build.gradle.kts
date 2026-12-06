plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.android")
}

val commits = providers.exec { commandLine("git", "rev-list", "--count", "HEAD") }
    .standardOutput.asText.get().trim().toInt()

val secrets = file(providers.gradleProperty("lirik.secrets").getOrElse("${System.getProperty("user.home")}/.config/lirik/android"))
val password = secrets.resolve("keystore.env").takeIf { it.exists() }?.readLines()
    ?.firstOrNull { it.startsWith("KEY_PASSWORD=") }?.substringAfter("=")

android {
    namespace = "io.github.zcag.lirik"
    compileSdk = 35

    defaultConfig {
        applicationId = "io.github.zcag.lirik"
        minSdk = 29
        targetSdk = 35
        versionCode = commits + rootProject.file("version-base").readText().trim().toInt()
        versionName = "1.$commits"
    }

    signingConfigs {
        if (password != null) create("release") {
            storeFile = secrets.resolve("release.jks")
            storePassword = password
            keyAlias = "lirik"
            keyPassword = password
        }
    }

    buildTypes {
        release {
            isMinifyEnabled = true
            isShrinkResources = true
            proguardFiles(getDefaultProguardFile("proguard-android-optimize.txt"), "proguard-rules.pro")
            signingConfig = signingConfigs.findByName("release")
        }
    }

    compileOptions {
        sourceCompatibility = JavaVersion.VERSION_17
        targetCompatibility = JavaVersion.VERSION_17
    }
}

kotlin { compilerOptions.jvmTarget = org.jetbrains.kotlin.gradle.dsl.JvmTarget.JVM_17 }

dependencies {
    implementation("androidx.core:core:1.15.0")
    implementation("androidx.webkit:webkit:1.12.1")
    implementation("io.github.zcag.nowstage:stage:0.1")
}
