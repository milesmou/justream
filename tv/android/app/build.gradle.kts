import java.util.Properties
import org.gradle.api.tasks.testing.Test

plugins {
    id("com.android.application")
    id("org.jetbrains.kotlin.plugin.compose")
    id("org.jetbrains.kotlin.plugin.serialization")
}

// The release key stays outside the repository. keystore.properties (ignored)
// names storeFile, storePassword, keyAlias and keyPassword.
val keystore = Properties().apply {
    rootProject.file("keystore.properties").takeIf { it.exists() }?.inputStream()?.use { load(it) }
}

val usePrebuiltTvCore = providers.gradleProperty("usePrebuiltTvCore").orNull.toBoolean()
if (!usePrebuiltTvCore) apply(from = "go-core.gradle.kts")

val explicitVersionCode = providers.gradleProperty("versionCode")
    .orNull
    ?.trim()
    ?.takeIf { it.isNotEmpty() }
    ?.let { raw ->
        raw.toIntOrNull()?.takeIf { it in 1..2_100_000_000 }
            ?: throw GradleException("Invalid Android versionCode property: $raw")
    }

android {
    namespace = "dev.margbug.mydouyin.tv"
    // AndroidX dependencies require a newer compile SDK than targetSdk 35.
    compileSdk {
        version = release(37) { minorApiLevel = 2 }
    }

    defaultConfig {
        applicationId = "com.tv.justream"
        minSdk = 23
        targetSdk = 35
        versionCode = explicitVersionCode ?: 37
        versionName = "0.1.36"
        // Release and prebuilt packages stay arm64-v8a only.
        ndk {
            abiFilters += listOf("arm64-v8a")
        }
    }

    androidResources {
        localeFilters += listOf("zh", "zh-rCN")
    }

    signingConfigs {
        if (keystore.isNotEmpty()) {
            create("release") {
                storeFile = rootProject.file(keystore.getProperty("storeFile"))
                storePassword = keystore.getProperty("storePassword")
                keyAlias = keystore.getProperty("keyAlias")
                keyPassword = keystore.getProperty("keyPassword")
            }
        }
    }

    buildTypes {
        debug {
            if (!usePrebuiltTvCore) {
                ndk {
                    abiFilters += listOf("x86_64")
                }
            }
        }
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

    buildFeatures {
        compose = true
        buildConfig = true
    }

    sourceSets.named("main") {
        if (!usePrebuiltTvCore) {
            jniLibs.setSrcDirs(listOf(layout.buildDirectory.dir("generated/tvCore")))
        }
    }

    packaging {
        // Sideloaded TV APKs ship directly without Play App Bundles: Deflate-compressing the
        // 16 KB-aligned Go core cuts single-ABI APKs from ~27 MiB to ~11.5 MiB and universal
        // APKs from ~51 MiB to ~20.5 MiB while extracting cleanly on Android 5.1 through 15+.
        jniLibs.useLegacyPackaging = true
        jniLibs.keepDebugSymbols += "**/libmydouyin_core.so" // already stripped by Go
        resources.excludes += listOf(
            "DebugProbesKt.bin",
            "META-INF/*.version",
            "META-INF/androidx/**/LICENSE.txt",
            "kotlin/**/*.kotlin_builtins",
        )
    }

    testOptions {
        unitTests.isIncludeAndroidResources = true
        unitTests.isReturnDefaultValues = true
    }
}

composeCompiler {
    stabilityConfigurationFiles.add(layout.projectDirectory.file("compose-stability.conf"))
}

// Robolectric's Compose/QR tests exhaust Gradle's 512 MiB default worker heap on Windows
// after the full suite has accumulated sandboxes; parallel forks with periodic recycling keep
// multi-SDK sandboxes from piling up in a single heap.
tasks.withType<Test>().configureEach {
    maxHeapSize = "1536m"
    maxParallelForks = providers.gradleProperty("testParallelForks")
        .map(String::toInt)
        .getOrElse((Runtime.getRuntime().availableProcessors() / 3).coerceIn(2, 4))
    forkEvery = 30
}

dependencies {
    val composeBom = "2026.09.00"
    val tvMaterial = "1.1.0"
    val activity = "1.13.0"
    val lifecycle = "2.10.0"
    val media3 = "1.11.1"
    val coil = "3.6.3"

    implementation(platform("androidx.compose:compose-bom:$composeBom"))
    implementation("androidx.compose.ui:ui")
    implementation("androidx.compose.foundation:foundation")
    implementation("androidx.tv:tv-material:$tvMaterial")
    implementation("androidx.activity:activity-compose:$activity")
    implementation("androidx.lifecycle:lifecycle-viewmodel-compose:$lifecycle")
    implementation("androidx.lifecycle:lifecycle-runtime-compose:$lifecycle")

    implementation("androidx.media3:media3-exoplayer:$media3")
    implementation("androidx.media3:media3-exoplayer-hls:$media3")
    implementation("androidx.media3:media3-exoplayer-dash:$media3")
    implementation("androidx.media3:media3-ui:$media3")
    implementation("androidx.media3:media3-datasource-okhttp:$media3")
    implementation("androidx.media3:media3-session:$media3")

    implementation("com.squareup.okhttp3:okhttp:4.12.0")
    implementation("org.jetbrains.kotlinx:kotlinx-serialization-json:1.13.0")
    implementation("org.jetbrains.kotlinx:kotlinx-coroutines-android:1.10.2")
    implementation("io.coil-kt.coil3:coil-compose:$coil")
    implementation("io.coil-kt.coil3:coil-network-okhttp:$coil")
    implementation("io.coil-kt.coil3:coil-gif:$coil")
    implementation("com.google.zxing:core:3.5.4")
    // Mainstream TVBox T3 DEX spiders (肥猫, PG, spring.jar, etc.) expect the host APK to provide Gson.
    implementation("com.google.code.gson:gson:2.11.0")

    testImplementation("junit:junit:4.13.2")
    testImplementation("com.squareup.okhttp3:mockwebserver:4.12.0")
    testImplementation("org.jetbrains.kotlinx:kotlinx-coroutines-test:1.10.2")
    testImplementation(platform("androidx.compose:compose-bom:$composeBom"))
    testImplementation("androidx.compose.ui:ui-test-junit4")
    debugImplementation("androidx.compose.ui:ui-test-manifest")
    testImplementation("org.robolectric:robolectric:4.14.1")
}
