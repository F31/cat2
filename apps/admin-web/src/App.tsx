import { lazy, Suspense, type ReactNode } from 'react'
import { Button, Result } from 'antd'
import { Navigate, Route, Routes } from 'react-router-dom'
import { getToken } from './auth'
import AdminLayout from './layout/AdminLayout'
import Login from './pages/Login'

const Dashboard = lazy(() => import('./pages/Dashboard'))
const Users = lazy(() => import('./pages/Users'))
const Contents = lazy(() => import('./pages/Contents'))
const Products = lazy(() => import('./pages/Products'))
const Reviews = lazy(() => import('./pages/Reviews'))
const Violations = lazy(() => import('./pages/Violations'))
const Orders = lazy(() => import('./pages/Orders'))
const Members = lazy(() => import('./pages/Members'))
const Organizations = lazy(() => import('./pages/Organizations'))
const Templates = lazy(() => import('./pages/Templates'))
const DeadLetters = lazy(() => import('./pages/DeadLetters'))
const FeatureFlags = lazy(() => import('./pages/FeatureFlags'))
const Settings = lazy(() => import('./pages/Settings'))
const AuditTrail = lazy(() => import('./pages/AuditTrail'))
const Exports = lazy(() => import('./pages/Exports'))
const Governance = lazy(() => import('./pages/Governance'))
const AiPrompts = lazy(() => import('./pages/AiPrompts'))
const Badges = lazy(() => import('./pages/Badges'))
const Roles = lazy(() => import('./pages/Roles'))
const SystemSettings = lazy(() => import('./pages/SystemSettings'))
const ChannelOperators = lazy(() => import('./pages/ChannelOperators'))
const ChannelOps = lazy(() => import('./pages/ChannelOps'))
const ChannelSettlements = lazy(() => import('./pages/ChannelSettlements'))
const Cubes = lazy(() => import('./pages/Cubes'))
const Circles = lazy(() => import('./pages/Circles'))
const VerifyCerts = lazy(() => import('./pages/VerifyCerts'))
const Affiliations = lazy(() => import('./pages/Affiliations'))
const IdentityChanges = lazy(() => import('./pages/IdentityChanges'))
const Onboardings = lazy(() => import('./pages/Onboardings'))
const Storage = lazy(() => import('./pages/Storage'))
const Feedback = lazy(() => import('./pages/Feedback'))
const DictPage = lazy(() => import('./pages/DictPage'))
const ProfileTemplates = lazy(() => import('./pages/ProfileTemplates'))
const MiniappSettings = lazy(() => import('./pages/MiniappSettings'))
const ChannelSettings = lazy(() => import('./pages/ChannelSettings'))
const MembershipPricing = lazy(() => import('./pages/MembershipPricing'))
const SmsSettings = lazy(() => import('./pages/SmsSettings'))
const OcrSettings = lazy(() => import('./pages/OcrSettings'))
const AiGatewaySettings = lazy(() => import('./pages/AiGatewaySettings'))
const User360 = lazy(() => import('./pages/User360'))

function RequireAuth({ children }: { children: ReactNode }) {
  return getToken() ? <>{children}</> : <Navigate to="/login" replace />
}

function PageLoading() {
  return <div style={{ padding: 48, color: '#8a8177' }}>加载中…</div>
}


function NotFound() {
  return (
    <Result
      status="404"
      title="页面不存在"
      subTitle="地址可能已变更，或该页面没有权限。"
      extra={
        <Button type="primary" onClick={() => { window.location.href = '/dashboard' }}>
          返回看板
        </Button>
      }
    />
  )
}

export default function App() {
  return (
    <Suspense fallback={<PageLoading />}>
      <Routes>
        <Route path="/login" element={<Login />} />
        <Route
          path="/"
          element={
            <RequireAuth>
              <AdminLayout />
            </RequireAuth>
          }
        >
          <Route index element={<Navigate to="/dashboard" replace />} />
          <Route path="dashboard" element={<Dashboard />} />
          <Route path="users" element={<Users />} />
          <Route path="contents" element={<Contents />} />
          <Route path="products" element={<Products />} />
          <Route path="reviews" element={<Reviews />} />
          <Route path="violations" element={<Violations />} />
          <Route path="orders" element={<Orders />} />
          <Route path="members" element={<Members />} />
          <Route path="organizations" element={<Organizations />} />
          <Route path="templates" element={<Templates />} />
          <Route path="dead-letters" element={<DeadLetters />} />
          <Route path="feature-flags" element={<FeatureFlags />} />
          <Route path="settings" element={<Settings />} />
          <Route path="audits" element={<AuditTrail />} />
          <Route path="exports" element={<Exports />} />
          <Route path="governance" element={<Governance />} />
          <Route path="ai-prompts" element={<AiPrompts />} />
          <Route path="badges" element={<Badges />} />
          <Route path="roles" element={<Roles />} />
          <Route path="system-settings" element={<SystemSettings />} />
          <Route path="channel-operators" element={<ChannelOperators />} />
          <Route path="channel-ops" element={<ChannelOps />} />
          <Route path="channel-settlements" element={<ChannelSettlements />} />
          <Route path="cubes" element={<Cubes />} />
          <Route path="circles" element={<Circles />} />
          <Route path="verify-certs" element={<VerifyCerts fixedType={1} />} />
          <Route path="verify-personal" element={<VerifyCerts group="personal" />} />
          <Route path="verify-org-cert" element={<VerifyCerts group="org" />} />
          <Route path="verify-person" element={<VerifyCerts fixedType={2} />} />
          <Route path="verify-person-org" element={<VerifyCerts fixedType={3} />} />
          <Route path="verify-institution" element={<VerifyCerts fixedType={5} />} />
          <Route path="verify-enterprise" element={<VerifyCerts fixedType={4} />} />
          <Route path="affiliations" element={<Affiliations />} />
          <Route path="identity-changes" element={<IdentityChanges />} />
          <Route path="onboardings" element={<Onboardings />} />
          <Route path="identity-review" element={<IdentityChanges />} />
          <Route path="storage" element={<Storage />} />
          <Route path="feedback" element={<Feedback />} />
          <Route path="dict" element={<DictPage />} />
          <Route path="profile-templates" element={<ProfileTemplates />} />
          <Route path="miniapp-settings" element={<MiniappSettings />} />
          <Route path="channel-settings" element={<ChannelSettings />} />
          <Route path="membership-pricing" element={<MembershipPricing />} />
          <Route path="sms-settings" element={<SmsSettings />} />
          <Route path="ocr-settings" element={<OcrSettings />} />
          <Route path="ai-gateway-settings" element={<AiGatewaySettings />} />
          <Route path="users/:id/360" element={<User360 />} />
        </Route>
        <Route path="*" element={<NotFound />} />
      </Routes>
    </Suspense>
  )
}
