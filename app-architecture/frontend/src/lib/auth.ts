import { NextAuthOptions } from "next-auth";
import KeycloakProvider from "next-auth/providers/keycloak";
import CredentialsProvider from "next-auth/providers/credentials";

export const authOptions: NextAuthOptions = {
  providers: [
    KeycloakProvider({
      clientId: process.env.KEYCLOAK_CLIENT_ID || "next-client",
      clientSecret: process.env.KEYCLOAK_CLIENT_SECRET || "",
      issuer: process.env.KEYCLOAK_ISSUER || "http://localhost:8080/realms/benchmark-realm",
    }),
    CredentialsProvider({
      id: "mock-tester",
      name: "Benchmark Tester (Quick Access)",
      credentials: {
        username: { label: "Username", type: "text", value: "tester" },
        password: { label: "Password", type: "password", value: "password123" },
      },
      async authorize(credentials) {
        if (credentials?.username === "tester") {
          return {
            id: "tester-uuid-001",
            name: "Benchmark Tester",
            email: "tester@benchmark.local",
            role: "benchmark-user",
          };
        }
        return null;
      },
    }),
  ],
  callbacks: {
    async jwt({ token, user, account }) {
      if (account?.access_token) {
        token.accessToken = account.access_token;
      }
      if (user) {
        token.user = user;
      }
      return token;
    },
    async session({ session, token }) {
      (session as any).accessToken = (token.accessToken as string) || "benchmark-dev-token";
      session.user = (token.user as any) || session.user;
      return session;
    },
  },
  session: {
    strategy: "jwt",
  },
  secret: process.env.NEXTAUTH_SECRET || "benchmark-nextauth-super-secret-key-32chars",
};
