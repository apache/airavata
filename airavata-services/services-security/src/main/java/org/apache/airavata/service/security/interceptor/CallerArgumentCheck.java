/**
 *
 * Licensed to the Apache Software Foundation (ASF) under one
 * or more contributor license agreements.  See the NOTICE file
 * distributed with this work for additional information
 * regarding copyright ownership.  The ASF licenses this file
 * to you under the Apache License, Version 2.0 (the
 * "License"); you may not use this file except in compliance
 * with the License.  You may obtain a copy of the License at
 *
 *   http://www.apache.org/licenses/LICENSE-2.0
 *
 * Unless required by applicable law or agreed to in writing,
 * software distributed under the License is distributed on an
 * "AS IS" BASIS, WITHOUT WARRANTIES OR CONDITIONS OF ANY
 * KIND, either express or implied.  See the License for the
 * specific language governing permissions and limitations
 * under the License.
 */
package org.apache.airavata.service.security.interceptor;

import org.apache.airavata.model.error.AuthorizationException;
import org.apache.airavata.service.security.VerifiedCaller;
import org.apache.thrift.TBase;
import org.apache.thrift.TFieldIdEnum;
import org.apache.thrift.meta_data.FieldMetaData;

import java.lang.reflect.Method;
import java.util.ArrayList;
import java.util.List;
import java.util.Map;
import java.util.Set;
import java.util.regex.Pattern;

/**
 * Checks that the gateway and the user named in the arguments of an API call are the caller's own.
 * Argument names are read from the generated Thrift classes; a method whose names are unknown is refused.
 */
class CallerArgumentCheck {

    private static final Set<String> GATEWAY_FIELDS = Set.of("gatewayId", "gatewayID");
    private static final Set<String> USER_ARGUMENTS =
            Set.of("userName", "username", "userId", "ownerId", "adminId", "requesterUsername");
    private static final Set<String> MODEL_USER_FIELDS =
            Set.of("userName", "userId", "owner", "ownerName", "requesterUsername");
    private static final Pattern READ_METHOD = Pattern.compile("(get|search|is|does|has|find)[A-Z].*");

    private final VerifiedCaller caller;
    private final Method method;
    private final SecurityCheck rule;

    CallerArgumentCheck(VerifiedCaller caller, Method method, SecurityCheck rule) {
        this.caller = caller;
        this.method = method;
        this.rule = rule;
    }

    void check(Object[] arguments) throws AuthorizationException {
        List<String> names = argumentNames(method);
        if (names.size() != arguments.length) {
            throw new AuthorizationException("The arguments of " + method.getName() + " cannot be checked.");
        }
        for (int i = 0; i < arguments.length; i++) {
            checkField(names.get(i), arguments[i], USER_ARGUMENTS);
            if (arguments[i] instanceof TBase) {
                checkModel((TBase<?, ?>) arguments[i]);
            }
        }
    }

    @SuppressWarnings({"unchecked", "rawtypes"})
    private void checkModel(TBase model) throws AuthorizationException {
        Map<? extends TFieldIdEnum, FieldMetaData> fields = FieldMetaData.getStructMetaDataMap(model.getClass());
        for (Map.Entry<? extends TFieldIdEnum, FieldMetaData> field : fields.entrySet()) {
            if (model.isSet(field.getKey())) {
                checkField(field.getValue().fieldName, model.getFieldValue(field.getKey()), MODEL_USER_FIELDS);
            }
        }
    }

    private void checkField(String name, Object value, Set<String> userFields) throws AuthorizationException {
        if (value == null) {
            return;
        }
        if (GATEWAY_FIELDS.contains(name) && !rule.anyGateway() && !caller.mayUseGateway((String) value)) {
            throw new AuthorizationException("The access token does not belong to the named gateway.");
        }
        if (userFields.contains(name) && !mayNameUser((String) value)) {
            throw new AuthorizationException("The access token does not belong to the named user.");
        }
    }

    private boolean mayNameUser(String user) {
        boolean ownName = rule.userArguments() == UserArguments.OWN_INTERNAL_USER_ID
                ? user.equals(caller.getInternalUserId())
                : user.equals(caller.getUsername());
        return ownName
                || rule.userArguments() == UserArguments.ANY_USER
                || caller.isGatewayAdmin()
                || caller.isServiceAccount()
                || caller.isReadOnlyGatewayAdmin() && READ_METHOD.matcher(method.getName()).matches();
    }

    /**
     * The generated class Service$method_args lists the arguments of Service.Iface.method in call order.
     */
    static List<String> argumentNames(Method method) throws AuthorizationException {
        for (Class<?> type = method.getDeclaringClass(); type != null; type = type.getSuperclass()) {
            for (Class<?> service : type.getInterfaces()) {
                try {
                    Class<?> declaring = service.getMethod(method.getName(), method.getParameterTypes()).getDeclaringClass();
                    Class<?> args = Class.forName(declaring.getEnclosingClass().getName() + "$" + method.getName() + "_args",
                            true, declaring.getClassLoader());
                    List<String> names = new ArrayList<>();
                    for (FieldMetaData field : argumentFields(args)) {
                        names.add(field.fieldName);
                    }
                    return names;
                } catch (NoSuchMethodException e) {
                    // Declared by another interface
                } catch (ReflectiveOperationException e) {
                    throw new AuthorizationException("The arguments of " + method.getName() + " cannot be checked.");
                }
            }
        }
        throw new AuthorizationException("The arguments of " + method.getName() + " cannot be checked.");
    }

    @SuppressWarnings("unchecked")
    private static Iterable<FieldMetaData> argumentFields(Class<?> args) throws ReflectiveOperationException {
        return ((Map<TFieldIdEnum, FieldMetaData>) args.getField("metaDataMap").get(null)).values();
    }
}
