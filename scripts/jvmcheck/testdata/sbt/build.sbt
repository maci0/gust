name := "answer"
scalaVersion := "2.12.21"
javacOptions ++= Seq("--release", "17")
ThisBuild / pushRemoteCacheTo := Some(MavenCache("fixture", file(sys.env("FIXTURE_CACHE"))))
