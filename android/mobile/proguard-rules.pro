# Keep kotlinx.serialization DTOs and companion serializers
-keepattributes *Annotation*, InnerClasses
-dontnote kotlinx.serialization.AnnotationsKt

-keepclassmembers class kotlinx.serialization.json.** {
    *** Companion;
}
-keepclasseswithmembers class kotlinx.serialization.json.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep,includedescriptorclasses class dev.agywatch.shared.**$$serializer { *; }
-keepclassmembers class dev.agywatch.shared.** {
    *** Companion;
}
-keepclasseswithmembers class dev.agywatch.shared.** {
    kotlinx.serialization.KSerializer serializer(...);
}
-keep class dev.agywatch.shared.** { *; }
