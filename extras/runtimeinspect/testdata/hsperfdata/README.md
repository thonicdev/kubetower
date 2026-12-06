# HotSpot performance files

One file per JDK, saved by the JVM itself as it exited, so no signal was sent:

    docker run --rm --memory=512m --cpus=2 -v "$PWD:/w" eclipse-temurin:<v>-jdk sh -c \
      'mkdir -p /tmp/c && javac -d /tmp/c /w/A.java &&
       java -Xmx64m [-XX:+UseG1GC|-XX:+UseParallelGC] \
         -Dapp.password=planted-secret-value -Dsecret.token=planted-token \
         -XX:+UsePerfData -XX:+PerfDataSaveToFile -XX:PerfDataSaveFile=/w/jdk<v>-<gc>.hsperfdata \
         -cp /tmp/c A'

`A.java` allocates for two seconds and starts four threads, two of them daemons.
`jdk25-live` was copied out of `/tmp/hsperfdata_root/` while the JVM ran, as the
route reads it. JDK 25 no longer writes `sun.os.hrt.ticks`.

The two `-D` properties are planted: the tests check that neither, nor any other
property or argument, leaves the route. Every file is little-endian (x86-64); the
big-endian case is the same files rewritten by the test.
