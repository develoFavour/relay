import type { NextConfig } from "next";

const nextConfig: NextConfig = {
  // Pin the workspace root: otherwise Turbopack may infer a parent
  // directory from a stray lockfile and ignore this project's lockfile.
  turbopack: {
    root: process.cwd(),
  },
  // Keep the tree free of generated agent instruction files.
  agentRules: false,
};

export default nextConfig;
