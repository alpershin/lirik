pluginManagement {
    repositories {
        google()
        mavenCentral()
        gradlePluginPortal()
    }
}
dependencyResolutionManagement {
    repositories {
        google()
        mavenCentral()
    }
}
rootProject.name = "lirik"
includeBuild(providers.gradleProperty("nowstage.dir").getOrElse("${System.getProperty("user.home")}/proj/nowstage"))
include(":app")
