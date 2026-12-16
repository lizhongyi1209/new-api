/*
Copyright (C) 2023-2026 QuantumNous

This program is free software: you can redistribute it and/or modify
it under the terms of the GNU Affero General Public License as
published by the Free Software Foundation, either version 3 of the
License, or (at your option) any later version.

This program is distributed in the hope that it will be useful,
but WITHOUT ANY WARRANTY; without even the implied warranty of
MERCHANTABILITY or FITNESS FOR A PARTICULAR PURPOSE. See the
GNU Affero General Public License for more details.

You should have received a copy of the GNU Affero General Public License
along with this program. If not, see <https://www.gnu.org/licenses/>.

For commercial licensing, please contact support@quantumnous.com
*/
import { zodResolver } from '@hookform/resolvers/zod'
import { Link } from '@tanstack/react-router'
import { CircleAlert, Info, Loader2 } from 'lucide-react'
import { useEffect, useMemo, useState, type ReactNode } from 'react'
import { useForm } from 'react-hook-form'
import { useTranslation } from 'react-i18next'
import { toast } from 'sonner'
import type { z } from 'zod'

import { Dialog } from '@/components/dialog'
import { PasswordInput } from '@/components/password-input'
import { Turnstile } from '@/components/turnstile'
import { Button } from '@/components/ui/button'
import {
  Form,
  FormControl,
  FormField,
  FormItem,
  FormLabel,
} from '@/components/ui/form'
import { Input } from '@/components/ui/input'
import { Label } from '@/components/ui/label'
import { register, wechatLoginByCode } from '@/features/auth/api'
import { AuthFieldMessage } from '@/features/auth/components/auth-field-message'
import { OAuthProviders } from '@/features/auth/components/oauth-providers'
import { UserAgreementDialog } from '@/features/auth/components/user-agreement-dialog'
import { registerFormSchema } from '@/features/auth/constants'
import { useAuthRedirect } from '@/features/auth/hooks/use-auth-redirect'
import { useEmailVerification } from '@/features/auth/hooks/use-email-verification'
import { useTurnstile } from '@/features/auth/hooks/use-turnstile'
import {
  authInputClass,
  authLabelClass,
  authLinkClass,
  authNoticeClass,
  authPasswordClass,
  authPrimaryButtonClass,
  authSecondaryButtonClass,
} from '@/features/auth/lib/auth-styles'
import {
  getAffiliateCode,
  saveAffiliateCode,
  setAcceptedAgreementVersion,
} from '@/features/auth/lib/storage'
import { useStatus } from '@/hooks/use-status'
import { handleServerError } from '@/lib/handle-server-error'
import { AuthOperationError } from '@/lib/secure-verification'
import { createServerError } from '@/lib/server-error-message'
import { cn } from '@/lib/utils'

// Sign-up rejections the server reports for one field, by message_key.
const SIGN_UP_FIELD_ERRORS: Record<
  string,
  {
    field: 'username' | 'email' | 'verification_code'
    type: string
    message: string
  }
> = {
  'Username already exists or has been deleted': {
    field: 'username',
    type: 'server',
    message: 'Already taken, try another',
  },
  'Email address is already in use': {
    field: 'email',
    type: 'email-taken',
    message: 'This email is already registered',
  },
  'Verification code is incorrect or has expired': {
    field: 'verification_code',
    type: 'server',
    message: 'Incorrect or expired',
  },
}

export function SignUpForm({
  className,
  ...props
}: React.HTMLAttributes<HTMLFormElement>) {
  const { t } = useTranslation()
  const [isLoading, setIsLoading] = useState(false)
  // A rejected sign-up that belongs to no single field is shown above the
  // button until the user edits the form.
  const [registerError, setRegisterError] = useState('')
  // Accounts need an inviter: the code comes from the invite link (?aff=).
  const [hasInviteCode] = useState(() =>
    Boolean(
      new URLSearchParams(window.location.search).get('aff')?.trim() ||
      getAffiliateCode()
    )
  )
  const [agreementRead, setAgreementRead] = useState(false)
  const [agreedToLegal, setAgreedToLegal] = useState(false)
  const [isAgreementOpen, setIsAgreementOpen] = useState(false)
  const [wechatCode, setWeChatCode] = useState('')
  const [isWeChatDialogOpen, setIsWeChatDialogOpen] = useState(false)
  const [isWeChatSubmitting, setIsWeChatSubmitting] = useState(false)
  const [turnstileWidgetKey, setTurnstileWidgetKey] = useState(0)
  const legalConsentErrorMessage = t('Please agree to the legal terms first')

  const { status } = useStatus()
  const {
    isTurnstileEnabled,
    turnstileSiteKey,
    turnstileToken,
    setTurnstileToken,
    validateTurnstile,
  } = useTurnstile()
  const { redirectToLogin, handleLoginResult } = useAuthRedirect()
  const {
    isSending: isSendingCode,
    secondsLeft,
    isActive,
    sendCode,
  } = useEmailVerification({
    turnstileToken,
    validateTurnstile,
  })

  const form = useForm<z.infer<typeof registerFormSchema>>({
    resolver: zodResolver(registerFormSchema),
    // Format checks run when a field loses focus, then on every change.
    mode: 'onTouched',
    defaultValues: {
      username: '',
      email: '',
      verification_code: '',
      password: '',
    },
  })

  const emailValue = form.watch('email')
  const emailVerificationRequired = !!status?.email_verification
  const requiresLegalConsent = Boolean(status?.user_agreement_enabled)
  const agreementVersion = status?.user_agreement_version ?? ''
  const consentMissing = requiresLegalConsent && !agreedToLegal
  const oauthRegisterEnabled =
    status?.oauth_register_enabled ??
    status?.data?.oauth_register_enabled ??
    true
  const hasWeChatLogin = Boolean(status?.wechat_login)
  const turnstileReady = !isTurnstileEnabled || Boolean(turnstileToken)

  const wechatQrCodeUrl = useMemo(() => {
    return (
      status?.wechat_qrcode ||
      status?.wechat_qr_code ||
      status?.wechat_qrcode_image_url ||
      status?.wechat_qr_code_image_url ||
      status?.wechat_account_qrcode_image_url ||
      status?.WeChatAccountQRCodeImageURL ||
      status?.data?.wechat_qrcode ||
      status?.data?.WeChatAccountQRCodeImageURL ||
      ''
    )
  }, [status])

  useEffect(() => {
    const subscription = form.watch(() => setRegisterError(''))
    return () => subscription.unsubscribe()
  }, [form])

  // OAuth and WeChat sign-ins started here may create the account, so they
  // carry the accepted agreement version.
  useEffect(() => {
    setAcceptedAgreementVersion(
      requiresLegalConsent && agreedToLegal ? agreementVersion : ''
    )
  }, [requiresLegalConsent, agreedToLegal, agreementVersion])
  useEffect(() => () => setAcceptedAgreementVersion(''), [])

  useEffect(() => {
    const aff = new URLSearchParams(window.location.search).get('aff')?.trim()
    if (aff) {
      saveAffiliateCode(aff)
    }
  }, [])

  const handleConsentClick = (event: React.MouseEvent) => {
    if (agreementRead) {
      setAgreedToLegal((current) => !current)
      return
    }
    event.preventDefault()
    setIsAgreementOpen(true)
  }

  const handleAgreementAccept = () => {
    setAgreementRead(true)
    setAgreedToLegal(true)
    setIsAgreementOpen(false)
  }

  async function onSubmit(data: z.infer<typeof registerFormSchema>) {
    if (consentMissing) {
      toast.error(legalConsentErrorMessage)
      return
    }

    if (emailVerificationRequired) {
      if (!data.email) {
        form.setError(
          'email',
          { message: 'Please enter your email' },
          { shouldFocus: true }
        )
        return
      }
      if (!data.verification_code) {
        form.setError(
          'verification_code',
          { message: 'Please enter the verification code' },
          { shouldFocus: true }
        )
        return
      }
    }

    if (!validateTurnstile()) return

    setIsLoading(true)
    try {
      const res = await register({
        username: data.username,
        password: data.password,
        email: data.email || undefined,
        verification_code: data.verification_code || undefined,
        aff_code: getAffiliateCode(),
        turnstile: turnstileToken,
        agreement_accepted: requiresLegalConsent ? agreedToLegal : undefined,
        agreement_version: requiresLegalConsent ? agreementVersion : undefined,
      })

      if (res?.success) {
        toast.success(t('Account created! Please sign in'))
        redirectToLogin()
      } else {
        // message_key is the server's stable untranslated message key.
        const rejected = SIGN_UP_FIELD_ERRORS[String(res?.message_key ?? '')]
        if (rejected) {
          form.setError(
            rejected.field,
            { type: rejected.type, message: rejected.message },
            { shouldFocus: true }
          )
        } else {
          setRegisterError(
            createServerError(res, t('Failed to create account')).message
          )
        }
      }
    } catch (error) {
      handleServerError(
        AuthOperationError.from(error, t('Failed to create account'))
      )
    } finally {
      setIsLoading(false)
    }
  }

  async function handleSendVerificationCode() {
    if (await sendCode(emailValue || '')) {
      setTurnstileToken('')
      setTurnstileWidgetKey((current) => current + 1)
    }
  }

  const handleOpenWeChatDialog = () => {
    if (requiresLegalConsent && !agreedToLegal) {
      toast.error(legalConsentErrorMessage)
      return
    }

    setIsWeChatDialogOpen(true)
  }

  const handleWeChatDialogChange = (open: boolean) => {
    setIsWeChatDialogOpen(open)
    if (!open) {
      setWeChatCode('')
      setIsWeChatSubmitting(false)
    }
  }

  async function handleWeChatLogin() {
    if (!wechatCode.trim()) {
      toast.error(t('Please enter the verification code'))
      return
    }

    setIsWeChatSubmitting(true)
    try {
      const res = await wechatLoginByCode(wechatCode)
      if (res?.success) {
        handleWeChatDialogChange(false)
        if (await handleLoginResult(res.data)) {
          toast.success(t('Signed in via WeChat'))
        }
      } else {
        handleServerError(createServerError(res, t('Login failed')))
      }
    } catch (error: unknown) {
      handleServerError(
        new AuthOperationError(t('Login failed'), undefined, { cause: error })
      )
    } finally {
      setIsWeChatSubmitting(false)
    }
  }

  let verificationCodeAction: ReactNode = t('Get code')
  if (isActive) {
    verificationCodeAction = t('Resend ({{seconds}}s)', {
      seconds: secondsLeft,
    })
  } else if (isSendingCode) {
    verificationCodeAction = <Loader2 className='h-4 w-4 animate-spin' />
  }

  const passwordField = (
    <FormField
      control={form.control}
      name='password'
      render={({ field }) => (
        <FormItem className='min-w-0 gap-1.5'>
          <FormLabel className={authLabelClass}>{t('Password')}</FormLabel>
          <FormControl>
            <PasswordInput
              placeholder={t('At least 8 characters')}
              autoComplete='new-password'
              className={authPasswordClass}
              {...field}
            />
          </FormControl>
          <AuthFieldMessage />
        </FormItem>
      )}
    />
  )

  return (
    <Form {...form}>
      <form
        onSubmit={form.handleSubmit(onSubmit)}
        className={cn('flex flex-col gap-4', className)}
        {...props}
      >
        {!hasInviteCode && (
          <div role='note' className={authNoticeClass.info}>
            <Info
              className='mt-0.5 h-4 w-4 shrink-0 text-[#2563eb]'
              aria-hidden='true'
            />
            <span>
              {t(
                'Registration on this site needs an invite link. Open this page from your invite link.'
              )}
            </span>
          </div>
        )}

        <FormField
          control={form.control}
          name='username'
          render={({ field }) => (
            <FormItem className='gap-1.5'>
              <FormLabel className={authLabelClass}>{t('Username')}</FormLabel>
              <FormControl>
                <Input
                  placeholder={t('4–20 letters, digits or underscores')}
                  autoComplete='username'
                  className={authInputClass}
                  {...field}
                />
              </FormControl>
              <AuthFieldMessage />
            </FormItem>
          )}
        />

        {emailVerificationRequired ? (
          <>
            <FormField
              control={form.control}
              name='email'
              render={({ field }) => (
                <FormItem className='gap-1.5'>
                  <FormLabel className={authLabelClass}>
                    {t('Email address')}
                  </FormLabel>
                  <div className='flex gap-2'>
                    <FormControl>
                      <Input
                        placeholder={t('name@example.com')}
                        type='email'
                        autoComplete='email'
                        className={authInputClass}
                        {...field}
                      />
                    </FormControl>
                    <Button
                      variant='outline'
                      type='button'
                      className={authSecondaryButtonClass}
                      disabled={
                        isLoading ||
                        isSendingCode ||
                        isActive ||
                        !emailValue ||
                        !turnstileReady
                      }
                      onClick={handleSendVerificationCode}
                    >
                      {verificationCodeAction}
                    </Button>
                  </div>
                  <AuthFieldMessage
                    render={(type) =>
                      type === 'email-taken' ? (
                        <>
                          {t('This email is already registered,')}{' '}
                          <Link to='/sign-in' className={authLinkClass}>
                            {t('sign in')}
                          </Link>
                        </>
                      ) : undefined
                    }
                  />
                </FormItem>
              )}
            />

            <div className='grid grid-cols-2 items-start gap-3 max-[899px]:gap-2.5'>
              <FormField
                control={form.control}
                name='verification_code'
                render={({ field }) => (
                  <FormItem className='min-w-0 gap-1.5'>
                    <FormLabel className={authLabelClass}>
                      {t('Verification code')}
                    </FormLabel>
                    <FormControl>
                      <Input
                        placeholder={t('6 digits')}
                        inputMode='numeric'
                        autoComplete='one-time-code'
                        className={authInputClass}
                        {...field}
                      />
                    </FormControl>
                    <AuthFieldMessage />
                  </FormItem>
                )}
              />
              {passwordField}
            </div>
          </>
        ) : (
          passwordField
        )}

        {isTurnstileEnabled && (
          <Turnstile
            key={turnstileWidgetKey}
            siteKey={turnstileSiteKey}
            onVerify={setTurnstileToken}
          />
        )}

        {requiresLegalConsent && (
          <label className='mt-0.5 flex cursor-pointer items-center gap-2.5 text-[13.5px] text-[#334155]'>
            <input
              type='checkbox'
              checked={agreedToLegal}
              onClick={handleConsentClick}
              onChange={() => {}}
              className='h-4 w-4 shrink-0 cursor-pointer accent-[#2563eb] max-[899px]:h-[18px] max-[899px]:w-[18px]'
            />
            {agreementRead ? (
              <span>
                {t('I have read and agree to the')}{' '}
                <button
                  type='button'
                  className={authLinkClass}
                  onClick={(event) => {
                    event.preventDefault()
                    setIsAgreementOpen(true)
                  }}
                >
                  {t('《User Agreement》')}
                </button>
              </span>
            ) : (
              <span className='text-[#64748b]'>
                {t('Please read the')}{' '}
                <button
                  type='button'
                  className={authLinkClass}
                  onClick={(event) => {
                    event.preventDefault()
                    setIsAgreementOpen(true)
                  }}
                >
                  {t('《User Agreement》')}
                </button>
                {t(', it is checked once you agree')}
              </span>
            )}
          </label>
        )}

        {registerError && (
          <div role='alert' className={authNoticeClass.danger}>
            <CircleAlert
              className='mt-0.5 h-4 w-4 shrink-0 text-[#dc2626]'
              aria-hidden='true'
            />
            <span>{registerError}</span>
          </div>
        )}

        <Button
          type='submit'
          className={authPrimaryButtonClass}
          disabled={
            isLoading || consentMissing || !turnstileReady || !hasInviteCode
          }
        >
          {isLoading ? <Loader2 className='h-4 w-4 animate-spin' /> : null}
          {t('Sign up')}
        </Button>

        {oauthRegisterEnabled && (
          <OAuthProviders
            status={status}
            disabled={isLoading || consentMissing || !hasInviteCode}
            onWeChatLogin={hasWeChatLogin ? handleOpenWeChatDialog : undefined}
            isWeChatLoading={isWeChatSubmitting}
          />
        )}
      </form>

      {requiresLegalConsent && (
        <UserAgreementDialog
          open={isAgreementOpen}
          onOpenChange={setIsAgreementOpen}
          onAccept={handleAgreementAccept}
        />
      )}

      {hasWeChatLogin && (
        <Dialog
          open={isWeChatDialogOpen}
          onOpenChange={handleWeChatDialogChange}
          title={t('WeChat sign in')}
          description={t(
            'Scan the QR code to follow the official account and reply with “验证码” to receive your verification code.'
          )}
          contentClassName='max-w-sm'
          headerClassName='text-left'
          contentHeight='auto'
          bodyClassName='space-y-4'
          footer={
            <>
              <Button
                type='button'
                variant='outline'
                onClick={() => handleWeChatDialogChange(false)}
                disabled={isWeChatSubmitting}
              >
                {t('Cancel')}
              </Button>
              <Button
                type='button'
                onClick={handleWeChatLogin}
                disabled={
                  isWeChatSubmitting ||
                  !wechatCode.trim() ||
                  (requiresLegalConsent && !agreedToLegal)
                }
                className='gap-2'
              >
                {isWeChatSubmitting ? (
                  <Loader2 className='h-4 w-4 animate-spin' />
                ) : null}
                {t('Confirm')}
              </Button>
            </>
          }
        >
          {wechatQrCodeUrl ? (
            <div className='flex justify-center'>
              <img
                src={wechatQrCodeUrl}
                alt={t('WeChat login QR code')}
                className='h-40 w-40 rounded-md border object-contain'
              />
            </div>
          ) : (
            <p className='text-muted-foreground text-sm'>
              {t('QR code is not configured. Please contact support.')}
            </p>
          )}
          <div className='grid gap-2'>
            <Label htmlFor='wechat-code'>{t('Verification code')}</Label>
            <Input
              id='wechat-code'
              placeholder={t('Enter the verification code')}
              value={wechatCode}
              onChange={(event) => setWeChatCode(event.target.value)}
              autoComplete='one-time-code'
            />
          </div>
        </Dialog>
      )}
    </Form>
  )
}
